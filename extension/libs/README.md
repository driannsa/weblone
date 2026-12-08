# Vendored libraries — provenance

These binaries are vendored because the Mihon extension build
(`build.sh`) compiles against them directly instead of resolving
them through Gradle. Recorded 2026-12-08 (plan §1.6). Verify with
`sha256sum *.jar *.aar` in this directory.

| File | Version | Upstream | SHA256 |
|---|---|---|---|
| extensions-lib-classes.jar | Mihon/Tachiyomi extension library (lib 1.6) | https://github.com/mihonapp/mihon (extensions-lib) | `4bc386f3475d9c4e0c4402de97a1f6baee6b91f48d3e269349828af87685ee17` |
| extlib.aar | Mihon extension library AAR (lib 1.6) | https://github.com/mihonapp/mihon (extensions-lib) | `a3b9cdbb878f1e73b070fd4ac28da5795a1a7ab601ce6d4f3279c1c4a26d3eb0` |
| kotlinx-serialization-core-jvm-1.7.3.jar | 1.7.3 | https://repo1.maven.org/maven2/org/jetbrains/kotlinx/kotlinx-serialization-core-jvm/1.7.3/ | `f0adde45864144475385cf4aa7e0b7feb27f61fcf9472665ed98cc971b06b1eb` |
| kotlinx-serialization-json-jvm-1.7.3.jar | 1.7.3 | https://repo1.maven.org/maven2/org/jetbrains/kotlinx/kotlinx-serialization-json-jvm/1.7.3/ | `b1e9138499ed8d20375edda3f2b1c95f3103a258eff6af9edc5ea07100f2b29c` |
| okhttp-4.12.0.jar | 4.12.0 | https://repo1.maven.org/maven2/com/squareup/okhttp3/okhttp/4.12.0/ | `b1050081b14bb7a3a7e55a4d3ef01b5dcfabc453b4573a4fc019767191d5f4e0` |
| okio-jvm-3.9.0.jar | 3.9.0 | https://repo1.maven.org/maven2/com/squareup/okio/okio-jvm/3.9.0/ | `ddc386ff14bd25d5c934167196eaf45b18de4f28e1c55a4db37ae594cbfd37e4` |
| rxjava-1.3.8.jar | 1.3.8 | https://repo1.maven.org/maven2/io/reactivex/rxjava/1.3.8/ | `387df880f226b01cea4b1026d96d34e1da27d5801562742cfce0413c21ef7690` |
