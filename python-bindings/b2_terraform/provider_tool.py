######################################################################
#
# File: python-bindings/b2_terraform/provider_tool.py
#
# Copyright 2021 Backblaze Inc. All Rights Reserved.
#
# License https://www.backblaze.com/using_b2_code.html
#
######################################################################

import base64
import itertools
import json
import sys
import traceback
from functools import cached_property

from class_registry import ClassRegistry
from humps import camelize, decamelize
from b2sdk.v2 import B2Api as B2ApiV2
from b2sdk.v3 import (
    B2Api,
    BucketRetentionSetting,
    EncryptionAlgorithm,
    EncryptionKey,
    EncryptionMode,
    EncryptionSetting,
    InMemoryAccountInfo,
)
from b2sdk.v3.exception import BadRequest, BucketIdNotFound, FileNotPresent
from b2_terraform.arg_parser import ArgumentParser
from b2_terraform.json_encoder import B2ProviderJsonEncoder


def change_keys(obj, converter):
    return {converter(k).replace('__', '_'): v for k, v in obj.items()}


def apply_or_none(func, value):
    return None if value is None else func(value)


class Command:
    # The registry for the subcommands, should be reinitialized  in subclass
    subcommands_registry = None

    def __init__(self, provider_tool: 'ProviderTool'):
        self.provider_tool = provider_tool

    @property
    def api(self) -> B2Api:
        return self.provider_tool.api

    @property
    def api_v2(self) -> B2ApiV2:
        return self.provider_tool.api_v2

    @classmethod
    def name(cls):
        return decamelize(cls.__name__)

    @classmethod
    def register_subcommand(cls, command_class):
        assert cls.subcommands_registry is not None, 'Initialize the registry class'
        name = command_class.name()
        decorator = cls.subcommands_registry.register(key=name)(command_class)
        return decorator

    @classmethod
    def get_parser(cls, subparsers=None, parents=None):
        if parents is None:
            parents = []

        name = cls.name()
        if subparsers is None:
            parser = ArgumentParser(prog=name, parents=parents)
        else:
            parser = subparsers.add_parser(name, parents=parents)

        if cls.subcommands_registry:
            if not parents:
                common_parser = ArgumentParser(add_help=False)
                common_parser.add_argument('OP')
                parents = [common_parser]

            subparsers = parser.add_subparsers(prog=parser.prog, title='usages', dest='CMD')
            subparsers.required = True
            for subcommand in cls.subcommands_registry.values():
                subcommand.get_parser(subparsers=subparsers, parents=parents)

        return parser

    def run(self, args, data_in):
        handler = getattr(self, args.OP)
        result = handler(**json.loads(data_in)) or {}
        data_out = json.dumps(
            result,
            cls=B2ProviderJsonEncoder,
            sort_keys=True,
        )
        return data_out

    def _postprocess(self, obj=None, **kwargs):
        if obj is not None:
            kwargs.update(obj.as_dict())
        # Convert any objects with as_dict() method to dicts recursively
        return self._convert_objects_to_dicts(kwargs)

    def _convert_objects_to_dicts(self, obj):
        """Recursively convert objects with as_dict() method to plain dicts."""
        if hasattr(obj, 'as_dict'):
            obj = obj.as_dict()

        if isinstance(obj, dict):
            return {k: self._convert_objects_to_dicts(v) for k, v in obj.items()}
        elif isinstance(obj, list):
            return [self._convert_objects_to_dicts(item) for item in obj]
        else:
            return obj


class B2Provider(Command):
    subcommands_registry = ClassRegistry()

    def run(self, args, data_in):
        self.provider_authorize_account(**json.loads(data_in))
        return {}

    def provider_authorize_account(
        self, *, provider_application_key_id, provider_application_key, provider_endpoint, **kwargs
    ):
        if not provider_application_key_id or not provider_application_key:
            raise RuntimeError('B2 Application Key and Application Key ID must be provided')

        self.api.authorize_account(
            provider_application_key_id, provider_application_key, provider_endpoint
        )


@B2Provider.register_subcommand
class ApplicationKey(Command):
    def data_source_read(self, *, key_name, **kwargs):
        next_id = None
        response = self.api.list_keys(next_id)
        for key in response:
            if key_name == key.key_name:
                return self._postprocess(key)

        raise RuntimeError(f'Could not find Application Key for "{key_name}"')

    def resource_create(self, *, apiver=None, **kwargs):
        if not apiver or apiver == 'v3':
            return self.resource_create_v3(**kwargs)
        if apiver == 'v2':
            return self.resource_create_v2(**kwargs)

        raise ValueError(f'Unrecognized apiver: {apiver}')

    def resource_create_v3(
        self,
        *,
        key_name,
        capabilities,
        bucket_ids,
        name_prefix,
        valid_duration_in_seconds,
        **kwargs,
    ):
        key = self.api.create_key(
            key_name=key_name,
            capabilities=capabilities,
            bucket_ids=bucket_ids or None,
            name_prefix=name_prefix or None,
            valid_duration_seconds=valid_duration_in_seconds or None,
        )
        return self._postprocess(key)

    def resource_create_v2(
        self, *, key_name, capabilities, bucket_id, name_prefix, valid_duration_in_seconds, **kwargs
    ):
        key = self.api_v2.create_key(
            key_name=key_name,
            capabilities=capabilities,
            bucket_id=bucket_id or None,
            name_prefix=name_prefix or None,
            valid_duration_seconds=valid_duration_in_seconds or None,
        )
        return self._postprocess(key)

    def resource_read(self, *, application_key_id, **kwargs):
        next_id = application_key_id
        response = self.api.list_keys(next_id)

        for key in response:
            if application_key_id == key.id_:
                return self._postprocess(key)

        return None  # no application key has been found

    def resource_delete(self, *, application_key_id, **kwargs):
        self.api.delete_key_by_id(application_key_id=application_key_id)

    def _postprocess(self, obj=None, **kwargs):
        kwargs.update(obj.as_dict())
        if bucket_ids := kwargs.get('bucketIds'):
            kwargs['bucketId'] = bucket_ids[0]
        elif bucket_id := kwargs.get('bucketId'):
            kwargs['bucketIds'] = [bucket_id]

        return kwargs


@B2Provider.register_subcommand
class Bucket(Command):
    def data_source_read(self, *, bucket_name, **kwargs):
        config_cors_rules = kwargs.get('cors_rules')
        bucket = self.api.get_bucket_by_name(bucket_name)
        return self._postprocess(bucket, config_cors_rules=config_cors_rules)

    def resource_create(
        self,
        *,
        bucket_name,
        bucket_type,
        bucket_info,
        cors_rules,
        file_lock_configuration,
        default_server_side_encryption,
        lifecycle_rules,
        **kwargs,
    ):
        params = self._preprocess(
            name=bucket_name,
            bucket_type=bucket_type,
            bucket_info=bucket_info,
            cors_rules=cors_rules,
            file_lock_configuration=file_lock_configuration,
            default_server_side_encryption=default_server_side_encryption,
            lifecycle_rules=lifecycle_rules,
        )
        # default retention (in file_lock_configuration) can only be set with update_bucket, not create_bucket :(
        default_retention = params.pop('default_retention', None)
        bucket = self.api.create_bucket(**params)
        if default_retention is not None:
            try:
                params = self._preprocess(
                    file_lock_configuration=file_lock_configuration,
                    bucket_type=bucket_type,
                    bucket_info=bucket_info,
                )
                params.pop(
                    'is_file_lock_enabled', None
                )  # this can only be set during bucket creation
                bucket = bucket.update(**params)
            except Exception as update_error:
                try:
                    self.api.delete_bucket(bucket)
                except Exception as rollback_error:
                    raise RuntimeError(
                        f'Failed to update bucket {bucket_name!r}: {update_error}; '
                        f'rollback failed, leaving bucket {bucket_name!r}: {rollback_error}'
                    ) from update_error
                raise

        return self._postprocess(bucket, config_cors_rules=cors_rules)

    def resource_read(self, *, bucket_id, **kwargs):
        try:
            bucket = self._bucket_from_service(bucket_id)
        except BucketIdNotFound:
            return None  # no bucket has been found
        return self._postprocess(bucket, config_cors_rules=kwargs.get('cors_rules'))

    def resource_update(
        self,
        bucket_id,
        account_id,
        bucket_type,
        bucket_info,
        cors_rules,
        file_lock_configuration,
        default_server_side_encryption,
        lifecycle_rules,
        **kwargs,
    ):
        params = self._preprocess(
            account_id=account_id,
            bucket_id=bucket_id,
            bucket_type=bucket_type,
            bucket_info=bucket_info,
            cors_rules=cors_rules,
            file_lock_configuration=file_lock_configuration,
            default_server_side_encryption=default_server_side_encryption,
            lifecycle_rules=lifecycle_rules,
        )
        params.pop('is_file_lock_enabled', None)  # this can only be set during bucket creation
        self.api.session.update_bucket(**params)
        bucket = self._bucket_from_service(bucket_id)
        return self._postprocess(bucket, config_cors_rules=cors_rules)

    def resource_delete(self, *, bucket_id, **kwargs):
        try:
            bucket = self.api.get_bucket_by_id(bucket_id)
        except BucketIdNotFound:
            return
        try:
            self.api.delete_bucket(bucket)
        except BadRequest as e:
            if e.code == 'bad_bucket_id':  # bucket was already deleted
                pass
            else:
                raise

    def _bucket_from_service(self, bucket_id):
        """Return the bucket described by b2_list_buckets.

        authorize_account caches a bucket-restricted key as id and name only.
        get_bucket_by_id returns that entry and skips the service, so file
        lock, encryption, lifecycle rules and revision come back as defaults.
        """
        found = self.api.list_buckets(bucket_id=bucket_id, use_cache=False)
        if not found:
            raise BucketIdNotFound(bucket_id)
        return found[0]

    def _preprocess(self, **kwargs):
        cors_rules = kwargs.pop('cors_rules', None)
        if cors_rules:
            for index, item in enumerate(cors_rules):
                cors_rules[index] = change_keys(item, converter=camelize)

        for file_lock_configuration in kwargs.pop('file_lock_configuration', ()):
            lock_enabled = file_lock_configuration.get('is_file_lock_enabled')
            default_retention_set = bool(file_lock_configuration.get('default_retention'))
            if default_retention_set and not lock_enabled:
                raise RuntimeError(
                    'default_retention can only be set if is_file_lock_enabled is true'
                )
            if 'is_file_lock_enabled' in file_lock_configuration:
                kwargs['is_file_lock_enabled'] = file_lock_configuration['is_file_lock_enabled']
            for default_retention in file_lock_configuration.get('default_retention', ()):
                period = default_retention.get('period') or None
                if isinstance(period, list):
                    period = period[0]
                mode = default_retention['mode']
                kwargs['default_retention'] = BucketRetentionSetting.from_bucket_retention_dict(
                    {'mode': None if mode == 'none' else mode, 'period': period}
                )

        default_server_side_encryption = kwargs.pop('default_server_side_encryption', None)
        if default_server_side_encryption:
            mode = default_server_side_encryption[0]['mode'] or None
            if mode:
                algorithm = apply_or_none(
                    EncryptionAlgorithm,
                    default_server_side_encryption[0]['algorithm'] or 'AES256',
                )
                default_server_side_encryption = EncryptionSetting(
                    mode=apply_or_none(EncryptionMode, mode),
                    algorithm=algorithm,
                )
            else:
                default_server_side_encryption = None
        else:
            default_server_side_encryption = None

        lifecycle_rules = kwargs.pop('lifecycle_rules', None)
        if lifecycle_rules:
            for index, item in enumerate(lifecycle_rules):
                days_from_hiding_to_deleting = item.get('days_from_hiding_to_deleting')
                if days_from_hiding_to_deleting == 0:
                    item['days_from_hiding_to_deleting'] = None
                days_from_uploading_to_hiding = item.get('days_from_uploading_to_hiding')
                if days_from_uploading_to_hiding == 0:
                    item['days_from_uploading_to_hiding'] = None
                days_from_starting_to_canceling_unfinished_large_files = item.get(
                    'days_from_starting_to_canceling_unfinished_large_files'
                )
                if days_from_starting_to_canceling_unfinished_large_files == 0:
                    item['days_from_starting_to_canceling_unfinished_large_files'] = None
                lifecycle_rules[index] = change_keys(item, converter=camelize)

        result = {
            'cors_rules': cors_rules,
            'default_server_side_encryption': default_server_side_encryption,
            'lifecycle_rules': lifecycle_rules,
            **kwargs,
        }
        return result

    def _postprocess(self, obj, config_cors_rules=None, **kwargs):
        kwargs.update(obj.as_dict())
        file_lock_configuration = kwargs['fileLockConfiguration'] = {}
        for key in ('isFileLockEnabled', 'defaultRetention'):
            value = kwargs.pop(key, None)
            if value is not None and value != {'mode': None}:
                file_lock_configuration[key] = value

        self._order_allowed_operations(kwargs.get('corsRules', []), config_cors_rules or [])
        return kwargs

    def _order_allowed_operations(self, cors_rules, config_cors_rules):
        # B2 does not necessarily return allowed_operations in the same order as they were set.
        # This can cause unnecessary diffs in the Terraform state.
        # In order to avoid this, we sort the allowed_operations in the same order as they were set.
        for cors_rules_item, config_cors_rules_item in zip(cors_rules, config_cors_rules):
            allowed_operations = cors_rules_item.get('allowedOperations', [])
            config_allowed_operations = (
                config_cors_rules_item.get('allowedOperations')
                or config_cors_rules_item.get('allowed_operations')
                or []
            )
            if allowed_operations:

                def sort_key(allowed_operation):
                    try:
                        return config_allowed_operations.index(allowed_operation)
                    except ValueError:
                        return -1

                allowed_operations.sort(key=sort_key)


@B2Provider.register_subcommand
class BucketFileVersion(Command):
    def resource_create(
        self,
        *,
        bucket_id,
        file_name,
        source,
        content_type,
        file_info,
        server_side_encryption,
        **kwargs,
    ):
        bucket = self.api.get_bucket_by_id(bucket_id)
        file_info = bucket.upload_local_file(
            **self._preprocess(
                local_file=source,
                file_name=file_name,
                content_type=content_type,
                file_info=file_info,
                server_side_encryption=server_side_encryption,
            ),
        )
        return self._postprocess(file_info, source=source, bucket_id=bucket_id)

    def resource_read(self, *, file_id, **kwargs):
        try:
            file_version = self.api.get_file_info(file_id)
        except FileNotPresent:
            return None
        return self._postprocess(file_version)

    def resource_delete(self, *, file_id, file_name, **kwargs):
        self.api.delete_file_version(file_id, file_name)

    def _preprocess(self, **kwargs):
        content_type = kwargs.pop('content_type') or None

        server_side_encryption = kwargs.pop('server_side_encryption')
        if server_side_encryption:
            mode = server_side_encryption[0]['mode'] or None
            if mode:
                customer_key = None
                algorithm = apply_or_none(
                    EncryptionAlgorithm, server_side_encryption[0]['algorithm'] or 'AES256'
                )
                if mode == 'SSE-C':
                    key = server_side_encryption[0]['key'][0]
                    # EncryptionKey only accepts raw bytes as keys, not base 64
                    customer_key = EncryptionKey(
                        secret=base64.b64decode(key['secret_b64'], validate=True),
                        key_id=key.get('key_id'),
                    )
                    customer_key_size = len(customer_key.secret or b'')
                    if customer_key_size != 32:
                        raise RuntimeError(f'Wrong key length ({customer_key_size})')
                server_side_encryption = EncryptionSetting(
                    mode=apply_or_none(EncryptionMode, mode),
                    algorithm=algorithm,
                    key=customer_key,
                )
            else:
                server_side_encryption = None
        else:
            server_side_encryption = None

        return {
            'content_type': content_type,
            'encryption': server_side_encryption,
            **kwargs,
        }


@B2Provider.register_subcommand
class BucketNotificationRules(Command):
    def data_source_read(self, *, bucket_id, **kwargs):
        bucket = self.api.get_bucket_by_id(bucket_id)
        rules = bucket.get_notification_rules()
        return self._postprocess(bucketId=bucket_id, notificationRules=rules)

    def resource_create(self, *, bucket_id, notification_rules, **kwargs):
        params = self._preprocess(notification_rules=notification_rules)
        bucket = self.api.get_bucket_by_id(bucket_id)
        rules = bucket.set_notification_rules(**params)
        return self._postprocess(bucketId=bucket_id, notificationRules=rules)

    def resource_read(self, *, bucket_id, **kwargs):
        try:
            bucket = self.api.get_bucket_by_id(bucket_id)
        except BucketIdNotFound:
            return None  # no bucket has been found

        rules = bucket.get_notification_rules()
        return self._postprocess(bucketId=bucket_id, notificationRules=rules)

    def resource_update(self, *, bucket_id, notification_rules, **kwargs):
        params = self._preprocess(notification_rules=notification_rules)
        bucket = self.api.get_bucket_by_id(bucket_id)
        rules = bucket.set_notification_rules(**params)
        return self._postprocess(bucketId=bucket_id, notificationRules=rules)

    def resource_delete(self, *, bucket_id, **kwargs):
        try:
            bucket = self.api.get_bucket_by_id(bucket_id)
        except BucketIdNotFound:
            return  # bucket that contains notification rules already removed

        bucket.set_notification_rules([])

    def _preprocess(self, **kwargs):
        notification_rules = []
        for notification_rule in kwargs.pop('notification_rules'):
            if not notification_rule['target_configuration'][0]['hmac_sha256_signing_secret']:
                del notification_rule['target_configuration'][0]['hmac_sha256_signing_secret']
            notification_rule['target_configuration'] = change_keys(
                notification_rule['target_configuration'][0], converter=camelize
            )
            notification_rule = change_keys(notification_rule, converter=camelize)
            notification_rules.append(notification_rule)

        return {
            'rules': notification_rules,
            **kwargs,
        }


@B2Provider.register_subcommand
class BucketFile(Command):
    def data_source_read(self, *, bucket_id, file_name, show_versions, **kwargs):
        bucket = self.api.get_bucket_by_id(bucket_id)
        file_versions = bucket.list_file_versions(file_name)
        if show_versions:
            file_versions = list(file_versions)
        else:
            try:
                latest = next(file_versions)
                file_versions = [latest]
            except StopIteration:
                file_versions = []

        return self._postprocess(
            bucketId=bucket_id,
            fileName=file_name,
            showVersions=show_versions,
            fileVersions=file_versions,
        )


@B2Provider.register_subcommand
class BucketFileSignedUrl(Command):
    def data_source_read(self, *, bucket_id, file_name, duration, **kwargs):
        bucket = self.api.get_bucket_by_id(bucket_id)
        auth_token = bucket.get_download_authorization(
            file_name_prefix=file_name, valid_duration_in_seconds=duration
        )
        base_url = bucket.get_download_url(file_name)
        signed_url = base_url + '?Authorization=' + auth_token
        return self._postprocess(
            bucketId=bucket_id,
            fileName=file_name,
            duration=duration,
            signedUrl=signed_url,
        )


@B2Provider.register_subcommand
class BucketFiles(Command):
    def data_source_read(
        self, *, bucket_id, folder_name, show_versions, recursive, max_results=10000, **kwargs
    ):
        if type(max_results) is not int or not 1 <= max_results <= 100000:
            raise ValueError('max_results must be between 1 and 100000')
        bucket = self.api.get_bucket_by_id(bucket_id)
        generator = bucket.ls(
            folder_name,
            latest_only=not show_versions,
            recursive=recursive,
            fetch_count=min(max_results + 1, 1000),
        )
        entries = list(itertools.islice(generator, max_results + 1))
        if len(entries) > max_results:
            raise ValueError(
                'bucket listing exceeds max_results; increase max_results (up to 100000) '
                'or narrow folder_name'
            )
        return self._postprocess(
            bucketId=bucket_id,
            folderName=folder_name,
            showVersions=show_versions,
            recursive=recursive,
            maxResults=max_results,
            fileVersions=[
                {'action': 'folder', 'bucketId': bucket_id, 'fileName': folder}
                if folder is not None
                else file_version_info
                for file_version_info, folder in entries
            ],
        )


@B2Provider.register_subcommand
class AccountInfo(Command):
    def data_source_read(self, **kwargs):
        account_info = self.api.account_info
        return {
            'accountId': account_info.get_account_id(),
            'allowed': [account_info.get_allowed()],
            'accountAuthToken': account_info.get_account_auth_token(),
            'apiUrl': account_info.get_api_url(),
            'downloadUrl': account_info.get_download_url(),
            's3ApiUrl': account_info.get_s3_api_url(),
            'recommendedPartSize': account_info.get_recommended_part_size(),
            'absoluteMinimumPartSize': account_info.get_absolute_minimum_part_size(),
        }


class ProviderTool:
    def __init__(self) -> None:
        self.account_info = InMemoryAccountInfo()

    @cached_property
    def api(self) -> B2Api:
        return B2Api(account_info=self.account_info)

    @cached_property
    def api_v2(self) -> B2ApiV2:
        return B2ApiV2(account_info=self.account_info)

    def run_command(self, argv) -> int:
        try:
            sys.stdin.reconfigure(encoding='utf-8')
            sys.stdout.reconfigure(encoding='utf-8')
            b2_provider = B2Provider(self)
            args = b2_provider.get_parser().parse_args(argv[1:])
            data_in = input().strip()
            b2_provider.run(args, data_in)
            command_class = b2_provider.subcommands_registry.get_class(args.CMD)
            command = command_class(self)
            data_out = command.run(args, data_in)
            print(data_out, end='')
        except Exception:
            traceback.print_exc(file=sys.stderr)
            return 1

        return 0


def main():
    return ProviderTool().run_command(sys.argv)


if __name__ == '__main__':
    sys.exit(main())
