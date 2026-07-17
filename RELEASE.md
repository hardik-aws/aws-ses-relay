# Releases

Releases are cut with [GoReleaser](https://goreleaser.com) and published on
every `v*` tag by [`.github/workflows/release.yml`](.github/workflows/release.yml).
The workflow first guards that the tagged commit is an ancestor of `origin/main`
(releases are main-only — a tag on a feature branch is rejected), runs the test
suite, then GoReleaser:

- cross-compiles `linux`/`darwin`/`windows` × `amd64`/`arm64` (CGO off) into
  `.tar.gz` (`.zip` on Windows) archives + `checksums.txt`, attached to a GitHub
  Release;
- builds and pushes multi-arch (`amd64` + `arm64`) images to Docker Hub as
  `hardikaws/aws-ses-relay:<version>` and `:latest`.

The binary is stamped with `version`/`commit`/`date` via `-ldflags` from the git
tag; `aws-ses-relay -version` prints the banner. See [`CHANGELOG.md`](CHANGELOG.md).

Cutting a release:

```sh
git tag v1.0.0
git push origin v1.0.0     # tag must point at a commit on main
```

Two repository secrets are required: `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN`
(a Docker Hub access token with write scope for the `hardikaws/aws-ses-relay`
repo).
