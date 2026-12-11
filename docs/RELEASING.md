# Releasing Bogie

A checklist for cutting a release, `vX.Y.Z` below. Past examples are
[`docs/release-notes/`](release-notes/). The maintainer merges. Whoever
prepares a PR opens it and does not merge it.

## Before tagging

1. **Release notes.** `docs/release-notes/vX.Y.Z.md` is merged to main. It has
   an "Upgrading" part and a "The compatibility promise" part. `docs/STATUS.md`
   is updated and does not say "unreleased".
2. **Book check.** Once a release candidate is ready (the SHA you intend to
   tag), ping Bogie Book in the Bogie Go room to compare the release with the
   manuscript: store signatures, generator output, and any file the book
   prints. The release notes then get a "Following the Bogie Book" section
   saying whether the book still works on the new version. The book installs
   `@v1.0.0` and prints its output, so say what, if anything, differs. For
   v1.1.0 it was only around the app: `app/boot.go`, `script/`, and
   `NewApplication` calling `Boot`. If no book compatibility note is needed,
   say so in the release PR. Merge any wording change before tagging.
3. **Prepare the follow-up PRs.** Draft them on branches so they open the
   moment the tag exists; do not open them yet if they depend on the tag.
   - bogie-go.com: releases page entry, docs pages, upgrading section,
     `llms.txt`, `FALLBACK_VERSION` in `build.py`. A docs guide that the
     release notes link to can be opened earlier.
   - README: quickstart, GIFs recorded from the installed release, and the
     version-history paragraph.
4. **Full `bin/ci` is green on the release SHA**, run on a clean checkout of
   origin/main at that SHA. It ends with `gh signoff`, posted on that exact
   SHA. Check with `gh api repos/bogie-go/bogie/commits/SHA/status`. It needs
   docker, golangci-lint v2 and enough free inodes and disk for the image
   build. Do not tag a SHA that is not signed off.

## Tagging

5. **Annotated tag** on that SHA, then push it:

   ```sh
   git tag -a vX.Y.Z SHA -m "Bogie vX.Y.Z"
   git push origin vX.Y.Z
   ```

   Never move or delete a pushed tag. Fix forward with the next patch.
6. **GitHub release** titled "Bogie vX.Y.Z", with the release notes as the body:

   ```sh
   gh release create vX.Y.Z --verify-tag --title "Bogie vX.Y.Z" \
     --notes-file docs/release-notes/vX.Y.Z.md --latest
   ```

7. **Verify from outside the repo.** Run `go install github.com/bogie-go/bogie@vX.Y.Z`,
   then `bogie version`. It must print vX.Y.Z. Check which `bogie` is first on
   `PATH`; a stale copy can shadow the new one.

## After tagging (right away)

8. **Open the bogie-go.com PR:** releases page, docs, `llms.txt`,
   `FALLBACK_VERSION`. Build with `BOGIE_VERSION=vX.Y.Z` and check the links.
9. **Open the README PR:** quickstart, GIFs, version history.
10. **Book compatibility note** on the site's book page, if step 2 said one is
    needed.
