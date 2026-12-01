//####################################################################
//
// File: b2/client_test.go
//
// Copyright 2026 Backblaze Inc. All Rights Reserved.
//
// License https://www.backblaze.com/using_b2_code.html
//
//####################################################################

package b2

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflogtest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func init() {
	switch os.Getenv("GO_WANT_B2_CLIENT_HELPER") {
	case "cancel-direct":
		if err := os.WriteFile(os.Getenv("B2_TEST_STARTED_FILE"), []byte("started"), 0o600); err != nil {
			os.Exit(2)
		}
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "cancel-launcher":
		worker := exec.Command(os.Args[0])
		worker.Env = append(os.Environ(), "GO_WANT_B2_CLIENT_HELPER=cancel-worker")
		worker.Stdin, worker.Stdout, worker.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := worker.Run(); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	case "cancel-worker":
		_, _ = io.Copy(io.Discard, os.Stdin)
		conn, err := net.DialTimeout("tcp", os.Getenv("B2_TEST_CANCEL_ADDRESS"), 5*time.Second)
		if err != nil {
			os.Exit(2)
		}
		_, _ = io.WriteString(conn, "started\n")
		var b [1]byte
		_, _ = conn.Read(b[:])
		_ = conn.Close()
		os.Exit(0)
	case "file-version-existing":
		_, _ = io.WriteString(os.Stdout, `{"fileId":"4_existing","fileName":"file.txt","action":"upload","size":3}`)
		os.Exit(0)
	case "notification-rules":
		input, err := io.ReadAll(os.Stdin)
		if err != nil || !bytes.Contains(input, []byte("Bearer custom-header-sentinel")) {
			os.Exit(2)
		}
		_, _ = io.WriteString(os.Stdout, `{"bucketId":"bucket-123","notificationRules":[{"name":"rule","targetConfiguration":{"targetType":"webhook","customHeaders":[{"name":"X-Webhook-Token","value":"Bearer custom-header-sentinel"}]}}]}`)
		os.Exit(0)
	case "stderr":
		_, _ = io.Copy(os.Stderr, os.Stdin)
		os.Exit(1)
	case "stderr-traceback":
		_, _ = io.WriteString(os.Stderr, "Traceback (most recent call last):\n  File \"provider_tool.py\", line 622, in run_command\n    return command()\nb2sdk.exception.Unauthorized: unauthorized\n")
		os.Exit(1)
	case "stderr-plain":
		_, _ = io.WriteString(os.Stderr, "plain bindings failure\n")
		os.Exit(1)
	}
	if os.Getenv("GO_WANT_B2_SIGNED_URL_HELPER") == "1" {
		_, _ = io.WriteString(os.Stdout, `{"bucketId":"bucket-123","fileName":"reports/file.txt","duration":3600,"signedUrl":"https://example.invalid/file?Authorization=bearer-credential"}`)
		os.Exit(0)
	}
}

// expiredContext is a context whose Err reports DeadlineExceeded once expire is called. It lets the test
// fire a deadline expiry at a chosen moment (after the child has started) instead of racing a real timer
// against process startup.
type expiredContext struct {
	context.Context
	cancel  context.CancelFunc
	expired atomic.Bool
}

func (c *expiredContext) expire() {
	c.expired.Store(true)
	c.cancel()
}

func (c *expiredContext) Err() error {
	if c.expired.Load() {
		return context.DeadlineExceeded
	}
	return c.Context.Err()
}

// A direct bindings child must be stopped when the context ends. The test waits for the child's startup
// marker, ends the context, and requires Apply to return within a bound far below the child's 30s
// self-exit, so a cancellation that does nothing cannot pass by waiting for the child to leave on its own.
func TestApplyStopsDirectChildOnContextDone(t *testing.T) {
	const (
		startBound = 60 * time.Second // hang guard only
		stopBound  = 5 * time.Second  // must stay well under the helper's 30s self-exit
	)
	for _, tc := range []struct {
		name string
		want error
		end  func(*expiredContext)
	}{
		{"canceled", context.Canceled, func(c *expiredContext) { c.cancel() }},
		{"deadline_exceeded", context.DeadlineExceeded, func(c *expiredContext) { c.expire() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "started")
			t.Setenv("GO_WANT_B2_CLIENT_HELPER", "cancel-direct")
			t.Setenv("B2_TEST_STARTED_FILE", marker)
			provider := New("test", os.Args[0])()
			client := Client{Exec: os.Args[0], DataSourcesMap: provider.DataSourcesMap}
			base, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx := &expiredContext{Context: base, cancel: cancel}

			done := make(chan error, 1)
			go func() { done <- client.Apply(ctx, OpDataSourceRead, &AccountInfoInput{}, nil) }()

			for deadline := time.After(startBound); ; {
				if raw, err := os.ReadFile(marker); err == nil && string(raw) == "started" {
					break
				}
				select {
				case err := <-done:
					t.Fatalf("Apply returned (err=%v) before the bindings child announced startup", err)
				case <-deadline:
					t.Fatalf("bindings child did not announce startup within %v", startBound)
				case <-time.After(10 * time.Millisecond):
				}
			}

			tc.end(ctx)
			select {
			case err := <-done:
				if !errors.Is(err, tc.want) {
					t.Errorf("Apply error = %v, want %v", err, tc.want)
				}
			case <-time.After(stopBound):
				t.Fatalf("Apply did not return within %v after the context ended; the child's 30s sleep was not interrupted", stopBound)
			}
		})
	}
}

func TestSanitizeForLogRedactsSensitiveInputValues(t *testing.T) {
	schemaMap := resourceB2BucketFileVersion().Schema
	schemaMap["top_secret"] = &schema.Schema{Type: schema.TypeString, Sensitive: true}

	input := map[string]interface{}{
		"bucket_id":  "bucket-123",
		"file_name":  "reports/file.txt",
		"top_secret": "top-secret",
		"server_side_encryption": []interface{}{
			map[string]interface{}{
				"mode":      "SSE-C",
				"algorithm": "AES256",
				"key": []interface{}{
					map[string]interface{}{
						"key_id":     "key-id",
						"secret_b64": "nested-secret",
					},
				},
			},
		},
	}

	sanitizer := logSanitizer{}
	safe := sanitizer.sanitizeForLog(input, schemaMap)
	if got := safe["top_secret"]; got != "***" {
		t.Fatalf("top-level sensitive value = %#v, want redacted", got)
	}
	if got := safe["bucket_id"]; got != "bucket-123" {
		t.Fatalf("non-sensitive bucket_id = %#v, want preserved", got)
	}

	encryption := safe["server_side_encryption"].([]interface{})[0].(map[string]interface{})
	key := encryption["key"].([]interface{})[0].(map[string]interface{})
	if got := key["secret_b64"]; got != "***" {
		t.Fatalf("nested sensitive value = %#v, want redacted", got)
	}
	if got := key["key_id"]; got != "key-id" {
		t.Fatalf("non-sensitive nested value = %#v, want preserved", got)
	}
}

func TestSanitizeForLogRedactsSignedURL(t *testing.T) {
	sanitizer := logSanitizer{}
	safe := sanitizer.sanitizeForLog(map[string]interface{}{
		"bucket_id":  "bucket-123",
		"file_name":  "reports/file.txt",
		"signed_url": "https://example.invalid/file?Authorization=bearer-credential",
	}, dataSourceB2BucketFileSignedUrl().Schema)

	if got := safe["signed_url"]; got != "***" {
		t.Fatalf("signed_url = %#v, want redacted", got)
	}
	if got := safe["file_name"]; got != "reports/file.txt" {
		t.Fatalf("non-sensitive file_name = %#v, want preserved", got)
	}
}

func TestApplyRedactsSensitiveInputLog(t *testing.T) {
	var logs bytes.Buffer
	ctx := tflogtest.RootLogger(context.Background(), &logs)
	t.Setenv("GO_WANT_B2_SIGNED_URL_HELPER", "1")

	input := BucketFileVersionInput{
		BucketId: "bucket-123",
		ServerSideEncryption: []interface{}{
			map[string]interface{}{
				"key": []interface{}{
					map[string]interface{}{
						"secret_b64": "nested-secret",
					},
				},
			},
		},
	}
	client := Client{
		Exec: os.Args[0],
		ResourcesMap: map[string]*schema.Resource{
			"b2_bucket_file_version": resourceB2BucketFileVersion(),
		},
	}

	if err := client.Apply(ctx, OpResourceCreate, &input, nil); err != nil {
		t.Fatalf("apply input: %s", err)
	}

	if got := logs.String(); strings.Contains(got, "nested-secret") {
		t.Fatalf("input log contains nested sensitive value: %s", got)
	}
	if got := logs.String(); !strings.Contains(got, `"secret_b64":"***"`) {
		t.Fatalf("input log does not contain redacted nested sensitive value: %s", got)
	}
}

func TestApplyRedactsCustomHeaderLogs(t *testing.T) {
	var logs bytes.Buffer
	ctx := tflogtest.RootLogger(context.Background(), &logs)
	t.Setenv("GO_WANT_B2_CLIENT_HELPER", "notification-rules")
	input := BucketNotificationRulesInput{
		BucketId: "bucket-123",
		NotificationRules: []interface{}{
			map[string]interface{}{
				"name": "rule",
				"target_configuration": []interface{}{
					map[string]interface{}{
						"target_type": "webhook",
						"custom_headers": []interface{}{
							map[string]interface{}{
								"name":  "X-Webhook-Token",
								"value": "Bearer custom-header-sentinel",
							},
						},
					},
				},
			},
		},
	}
	client := Client{
		Exec: os.Args[0],
		ResourcesMap: map[string]*schema.Resource{
			"b2_bucket_notification_rules": resourceB2BucketNotificationRules(),
		},
	}
	var output BucketNotificationRulesOutput
	if err := client.Apply(ctx, OpResourceCreate, &input, &output); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logs.String(), "custom-header-sentinel") {
		t.Error("debug log contains custom header value sentinel")
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var record map[string]interface{}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{"input", "output"} {
			if value, ok := record[field]; ok {
				seen[field] = true
				rules := value.(map[string]interface{})["notification_rules"].([]interface{})
				target := rules[0].(map[string]interface{})["target_configuration"].([]interface{})
				headers := target[0].(map[string]interface{})["custom_headers"].([]interface{})
				header := headers[0].(map[string]interface{})
				if header["value"] != "***" || header["name"] != "X-Webhook-Token" {
					t.Errorf("%s log must mask header value and preserve header name", field)
				}
			}
		}
	}
	if !seen["input"] || !seen["output"] {
		t.Error("expected both input and output debug records")
	}
	if value := output.NotificationRules[0].TargetConfiguration.CustomHeaders[0].Value; value != "Bearer custom-header-sentinel" {
		t.Error("logging changed the returned custom header value")
	}
}

func TestApplyRedactsBindingStderr(t *testing.T) {
	cases := []struct {
		name     string
		input    ResourceSchema
		resource *schema.Resource
		secrets  []string
	}{
		{
			name: "SSE-C key",
			input: &BucketFileVersionInput{
				BucketId: "bucket-123",
				ServerSideEncryption: []interface{}{
					map[string]interface{}{
						"key": []interface{}{
							map[string]interface{}{"secret_b64": "sse-key-sentinel"},
						},
					},
				},
			},
			resource: resourceB2BucketFileVersion(),
			secrets:  []string{"sse-key-sentinel"},
		},
		{
			name: "webhook signing secret",
			input: &BucketNotificationRulesInput{
				BucketId: "bucket-123",
				NotificationRules: []interface{}{
					map[string]interface{}{
						"target_configuration": []interface{}{
							map[string]interface{}{
								"hmac_sha256_signing_secret": "hmac-secret-sentinel",
								"custom_headers": []interface{}{
									map[string]interface{}{
										"name":  "X-Webhook-Token",
										"value": "Bearer header-\"quoted\"\nsentinel",
									},
								},
							},
						},
					},
				},
			},
			resource: resourceB2BucketNotificationRules(),
			secrets:  []string{"hmac-secret-sentinel"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			ctx := tflogtest.RootLogger(context.Background(), &logs)
			t.Setenv("GO_WANT_B2_CLIENT_HELPER", "stderr")
			client := Client{
				Exec:             os.Args[0],
				ApplicationKey:   "provider-key-sentinel",
				ApplicationKeyId: "provider-id-sentinel",
				ResourcesMap: map[string]*schema.Resource{
					"b2_" + tc.input.ResourceName(): tc.resource,
				},
			}
			err := client.Apply(ctx, OpResourceCreate, tc.input, nil)
			if err == nil {
				t.Fatal("expected a binding error")
			}
			for _, secret := range append(tc.secrets, "provider-key-sentinel", "provider-id-sentinel") {
				if strings.Contains(err.Error(), secret) || strings.Contains(logs.String(), secret) {
					t.Errorf("binding error or log contains %s", secret)
				}
			}
			if !strings.Contains(err.Error(), "bucket-123") || !strings.Contains(logs.String(), "Error in pybindings") {
				t.Error("binding error must retain non-sensitive context and be logged")
			}
		})
	}
}

func TestApplyReturnsBindingsErrorText(t *testing.T) {
	tests := []struct {
		name   string
		helper string
		want   string
	}{
		{
			name:   "traceback",
			helper: "stderr-traceback",
			want:   "b2_bucket_file_version resource_create failed: b2sdk.exception.Unauthorized: unauthorized",
		},
		{
			name:   "plain stderr",
			helper: "stderr-plain",
			want:   "b2_bucket_file_version resource_create failed: plain bindings failure",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GO_WANT_B2_CLIENT_HELPER", tc.helper)
			client := Client{
				Exec: os.Args[0],
				ResourcesMap: map[string]*schema.Resource{
					"b2_bucket_file_version": resourceB2BucketFileVersion(),
				},
			}

			err := client.Apply(context.Background(), OpResourceCreate, &BucketFileVersionInput{BucketId: "bucket-123"}, nil)
			if err == nil {
				t.Fatal("expected a binding error")
			}
			if got := err.Error(); got != tc.want {
				t.Errorf("binding error = %q, want %q", got, tc.want)
			}
			if strings.Contains(err.Error(), "Traceback (most recent call last):") {
				t.Error("binding error contains the Python traceback")
			}
			if !strings.Contains(err.Error(), "b2_") || !strings.Contains(err.Error(), " failed:") {
				t.Error("binding error does not name the failed operation")
			}
			if !strings.HasSuffix(err.Error(), "unauthorized") && tc.name == "traceback" {
				t.Error("binding error does not end with the reported error")
			}
		})
	}
}

func TestApplyLogsFullRedactedBindingTraceback(t *testing.T) {
	var logs bytes.Buffer
	ctx := tflogtest.RootLogger(context.Background(), &logs)
	t.Setenv("GO_WANT_B2_CLIENT_HELPER", "stderr-traceback")
	client := Client{
		Exec: os.Args[0],
		ResourcesMap: map[string]*schema.Resource{
			"b2_bucket_file_version": resourceB2BucketFileVersion(),
		},
	}

	err := client.Apply(ctx, OpResourceCreate, &BucketFileVersionInput{BucketId: "bucket-123"}, nil)
	if err == nil {
		t.Fatal("expected a binding error")
	}
	if got, want := err.Error(), "b2_bucket_file_version resource_create failed: b2sdk.exception.Unauthorized: unauthorized"; got != want {
		t.Errorf("binding error = %q, want %q", got, want)
	}
	if strings.Contains(err.Error(), "Traceback (most recent call last):") {
		t.Error("binding error contains the Python traceback")
	}
	for _, text := range []string{
		"Traceback (most recent call last):",
		`File \"provider_tool.py\", line 622, in run_command`,
		"b2sdk.exception.Unauthorized: unauthorized",
	} {
		if !strings.Contains(logs.String(), text) {
			t.Errorf("debug log does not contain %q: %s", text, logs.String())
		}
	}
}

func TestLogSanitizerRedactsEscapedAndOverlappingValues(t *testing.T) {
	sanitizer := logSanitizer{}
	sanitizer.mask("secret")
	sanitizer.mask("secret-with-suffix")
	sanitizer.mask("Bearer header-\"quoted\"\nsentinel")
	sanitizer.mask("single'quote\nsecret")
	cases := []struct {
		text string
		want string
	}{
		{"failure: secret-with-suffix", "failure: ***"},
		{`{"value":"Bearer header-\"quoted\"\nsentinel"}`, `{"value":"***"}`},
		{`InvalidHeader('Bearer header-"quoted"\nsentinel')`, `InvalidHeader('***')`},
		{`ValueError('single\'quote\nsecret')`, `ValueError('***')`},
	}
	for _, tc := range cases {
		if got := sanitizer.redactText(tc.text, "", ""); got != tc.want {
			t.Errorf("redacted error = %q, want %q", got, tc.want)
		}
	}
}

func TestLogSanitizerRedactsPythonStringRenderings(t *testing.T) {
	tests := []struct {
		name   string
		secret string
		text   string
		want   string
	}{
		{
			name:   "control byte in repr",
			secret: "ab\bcd",
			text:   "Traceback: ValueError('ab\\x08cd')",
			want:   "Traceback: ValueError('***')",
		},
		{
			name:   "control byte in JSON ensure ASCII",
			secret: "ab\bcd",
			text:   `{"value":"ab\u0008cd"}`,
			want:   `{"value":"***"}`,
		},
		{
			name:   "control byte in Python JSON",
			secret: "ab\bcd",
			text:   `{"value":"ab\bcd"}`,
			want:   `{"value":"***"}`,
		},
		{
			name:   "non-ASCII in JSON ensure ASCII",
			secret: "pässwörd",
			text:   `{"value":"p\u00e4ssw\u00f6rd"}`,
			want:   `{"value":"***"}`,
		},
		{
			name:   "non-ASCII literal repr",
			secret: "pässwörd",
			text:   "Traceback: ValueError('pässwörd')",
			want:   "Traceback: ValueError('***')",
		},
		{
			name:   "non-printable non-ASCII repr",
			secret: "a\u00a0b",
			text:   "Traceback: ValueError('a\\xa0b')",
			want:   "Traceback: ValueError('***')",
		},
		{
			name:   "astral in JSON ensure ASCII",
			secret: "key😀value",
			text:   `{"value":"key\ud83d\ude00value"}`,
			want:   `{"value":"***"}`,
		},
		{
			name:   "single quote repr",
			secret: `it's "x"`,
			text:   `Traceback: ValueError('it\'s "x"')`,
			want:   `Traceback: ValueError('***')`,
		},
		{
			name:   "double quote repr",
			secret: `it's "x"`,
			text:   `Traceback: ValueError("it's \"x\"")`,
			want:   `Traceback: ValueError("***")`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sanitizer := logSanitizer{}
			sanitizer.mask(tc.secret)
			if got := sanitizer.redactText(tc.text, "", ""); got != tc.want {
				t.Errorf("redacted error = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLogSanitizerRedactsOverlappingAndAdjacentSecrets(t *testing.T) {
	tests := []struct {
		name    string
		secrets []string
		text    string
		want    string
	}{
		{
			name:    "overlap",
			secrets: []string{"token", "oken-secret"},
			text:    "x token-secret y",
			want:    "x *** y",
		},
		{
			name:    "adjacent",
			secrets: []string{"aaa", "bbb"},
			text:    "aaabbb",
			want:    "***",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sanitizer := logSanitizer{}
			for _, secret := range tc.secrets {
				sanitizer.mask(secret)
			}
			if got := sanitizer.redactText(tc.text, "", ""); got != tc.want {
				t.Errorf("redacted error = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLogSanitizerDoesNotUseLogOnlyValuesForStderr(t *testing.T) {
	sanitizer := logSanitizer{}
	safe := sanitizer.sanitizeForLog(map[string]interface{}{
		"notification_rules": []interface{}{
			map[string]interface{}{
				"target_configuration": []interface{}{
					map[string]interface{}{
						"custom_headers": []interface{}{
							map[string]interface{}{
								"name":  "X-Webhook-Token",
								"value": "1",
							},
						},
					},
				},
			},
		},
	}, resourceB2BucketNotificationRules().Schema)

	rules := safe["notification_rules"].([]interface{})
	target := rules[0].(map[string]interface{})["target_configuration"].([]interface{})
	header := target[0].(map[string]interface{})["custom_headers"].([]interface{})[0].(map[string]interface{})
	if got := header["value"]; got != "***" {
		t.Fatalf("log-only header value = %q, want redacted", got)
	}
	if got := sanitizer.redactText("HTTP (400) at line 619", "", ""); got != "HTTP (400) at line 619" {
		t.Errorf("redacted error = %q, want unchanged", got)
	}
}

func TestLogSanitizerRedactsBasicAuth(t *testing.T) {
	sanitizer := logSanitizer{}
	if got := sanitizer.redactText("Authorization: Basic a2lkOnNlY3JldA==", "kid", "secret"); got != "Authorization: Basic ***" {
		t.Errorf("redacted error = %q, want %q", got, "Authorization: Basic ***")
	}
}
