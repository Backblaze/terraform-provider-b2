# Release Process

A security or bug-fix patch never ships bundled with a breaking change. If both are ready, cut the patch release first and alone; the breaking change follows in its own release.

- Install dependencies:
  - `make deps`
- When retiring a resource or attribute, set its schema `Deprecated` field to explain the replacement or next step. Terraform shows this forward-looking notice during planning.
- Update the release history in `CHANGELOG.md`:
  - Change "Unreleased" to the current release version and date.
  - Create empty "Unreleased" section.
  - Add proper link to the new release (at the bottom of the file). Use GitHub [compare feature](https://docs.github.com/en/free-pro-team@latest/github/committing-changes-to-your-project/comparing-commits#comparing-tags) between two tags.
  - Update "Unreleased" link (at the bottom of the file).
- Run linters:
  - `make lint`
- Run tests:
  - `export B2_TEST_APPLICATION_KEY=your_app_key`
  - `export B2_TEST_APPLICATION_KEY_ID=your_app_key_id`
  - `make testacc`
- Update docs:
  - `make docs`
- Commit and push to GitHub, then wait for CI workflow to complete successfully.
  - No need to make a branch. Push straight to `master`.
- Run the live B2 acceptance tests on that commit and wait for them to pass:
  - `gh workflow run live-b2.yml --ref master`
  - The CD workflow refuses to publish a release unless `live-b2.yml` has succeeded on the tagged commit. If `master` moved on before the run started, push the tag first, run `gh workflow run live-b2.yml --ref vx.x.x`, then re-run the failed CD jobs.
  - Live runs share one B2 account and queue one at a time; GitHub keeps only the newest waiting run, so do not dispatch another while the release run is waiting.
- Tag in git and push tag to `origin`.  (Version tags look like `v0.4.6`.)
  - `git tag -a vx.x.x -m "vx.x.x"`
  - `git push origin vx.x.x`
- Wait for CD workflow to complete successfully.
  - Verify that the GitHub release is created, with:
    - the title `vx.x.x`;
    - the `CHANGELOG.md` entry for that version as its body (`gh release view vx.x.x --json body --jq .body`);
    - the assets `terraform-provider-b2_x.x.x_SHA256SUMS` and `terraform-provider-b2_x.x.x_SHA256SUMS.sig`, and a signature that verifies with the release signing key: `gh release download vx.x.x --pattern '*_SHA256SUMS*'`, then `gpg --verify terraform-provider-b2_x.x.x_SHA256SUMS.sig terraform-provider-b2_x.x.x_SHA256SUMS`.
  - Verify that the release has been uploaded to the Terraform Registry
