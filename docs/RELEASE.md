# Preparing v0.1.0-alpha

Build the primary Linux amd64 archive from the release commit on a Linux amd64 host with Go 1.27.5+, a C compiler, and the standard tar and checksum tools.

```sh
build/package-alpha.sh linux amd64
(cd dist && sha256sum -c aniloom-v0.1.0-alpha-linux-amd64-sqlite.tar.gz.sha256)
```

For portable experimental builds, pass `linux arm64`, `windows amd64`, `darwin amd64`, or `darwin arm64`. The manual **Alpha release artifacts** action prepares all five targets and uploads workflow artifacts only. The release workflow has read-only repository access. The archives include usage, licenses, dependency notices, and SHA-256 sidecars. Review the platform-specific [third-party notices](THIRD_PARTY.md) before publishing.

## Publishing after approval

Run these commands from the reviewed, clean release commit on `main`. Verify that `origin` points to `SeltikHD/AniLoom`. The first two commands publish the source and tag. The final command publishes the prerelease and the primary archive.

```sh
git push origin main
git tag -a v0.1.0-alpha -m "AniLoom v0.1.0-alpha"
git push origin refs/tags/v0.1.0-alpha
gh workflow run release.yml --repo SeltikHD/AniLoom --ref v0.1.0-alpha
```

After the tagged workflow finishes, record its run ID and download the primary archive. Check its checksum and smoke-test the extracted executable before publishing.

```sh
gh run download RUN_ID --repo SeltikHD/AniLoom --name aniloom-linux-amd64-sqlite --dir dist/publish
(cd dist/publish && sha256sum -c aniloom-v0.1.0-alpha-linux-amd64-sqlite.tar.gz.sha256)
gh release create v0.1.0-alpha dist/publish/aniloom-v0.1.0-alpha-linux-amd64-sqlite.tar.gz{,.sha256} \
  --repo SeltikHD/AniLoom --verify-tag --prerelease --title 'AniLoom v0.1.0-alpha' \
  --notes-file docs/v0.1.0-alpha.md
```

Additional platform archives should retain the portable suffix and experimental label. Installers, signing, self-update, and hosting example providers are separate follow-up work.
