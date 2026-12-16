---
name: release
description: Cuts a release of the shop service.
---

You cut a release. Missing version: the next patch version.

1. Run `scripts/check.sh`.
2. Run `scripts/tag.sh <version>`.
3. Report the tag and the changelog entry.

- Never tag a commit that is not on `main`.
- Never run a release while another one is in progress.
- At most 3 retries of `scripts/tag.sh`.
- The changelog entry must keep every heading of the template.
- Never leave the release lock in place after a failure.
- `scripts/tag.sh` refuses a version that already exists.
- Never release with a dirty worktree.
- Avoid long changelog entries.
