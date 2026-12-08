# WeebClone Mihon extension

A Mihon/Tachiyomi extension backed by the weebclone server.

## Versioning (§3.8)

**Gradle is the version authority.** `gradle.properties` holds
`extVersionCode` / `extVersionName` (currently 6 / "1.7.0");
`weebclone/build.gradle.kts` reads them, and the manual
`build.sh` toolchain reads the same file for its aapt2 stamping.
Never hard-code a version anywhere else.

Version scheme: `versionName` is semver-ish `MAJOR.MINOR.PATCH`
where the first two components double as the Mihon
extension-lib version ("1.7" must be in Mihon's
SUPPORTED_LIB_VERSIONS; the manifest also declares
`tachiyomix.extensionLib`). `versionCode` increments by 1 every
release.

## API base URL

The extension's `baseUrl` is `BuildConfig.API_BASE_URL`,
generated from the `apiBaseUrl` gradle property (default: the
production deployment). A staging build:

```sh
gradle -PapiBaseUrl=https://staging.example :weebclone:assembleRelease
```

Note: `build.sh` (the manual kotlinc/d8/aapt2 path) compiles
the same source, so it picks up the BuildConfig value only when
the source's generated BuildConfig is present — for manual
builds, edit `apiBaseUrl` in `gradle.properties` and regenerate,
or accept the production default.

## Builds

- Gradle: `./gradlew :weebclone:assembleRelease` (needs the
  Android SDK + plugin downloads).
- Manual: `build.sh` (pinned local toolchain under
  `~/workspace/system/`; used where Gradle plugin downloads are
  not possible). Both paths must produce the same version —
  if their outputs ever disagree, Gradle wins.
