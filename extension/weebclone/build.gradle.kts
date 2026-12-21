plugins {
    id("com.android.library") version "8.5.2"
    id("org.jetbrains.kotlin.android") version "2.0.21"
    id("org.jetbrains.kotlin.plugin.serialization") version "2.0.21"
}

android {
    namespace = "eu.kanade.tachiyomi.extension.en.weebclone"
    compileSdk = 34

    defaultConfig {
        minSdk = 21
        // Version authority is gradle.properties (§3.8):
        // extVersionCode / extVersionName. Mihon derives the
        // extension-lib version from versionName when the
        // tachiyomix.extensionLib float meta-data is absent:
        //   versionName.substringBeforeLast('.').toDoubleOrNull()
        // "1.7" must stay in Mihon's SUPPORTED_LIB_VERSIONS —
        // bump the manifest meta-data instead if it ever is not.
        versionCode = providers.gradleProperty("extVersionCode").get().toInt()
        versionName = providers.gradleProperty("extVersionName").get()
        // API base URL as a BuildConfig field (§3.8): staging
        // builds override with -PapiBaseUrl=...
        buildConfigField("String", "API_BASE_URL",
            "\"" + providers.gradleProperty("apiBaseUrl").get() + "\"")
    }

    buildFeatures {
        buildConfig = true
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions {
        jvmTarget = "17"
    }
}

dependencies {
    // Extension API stubs (provided by Mihon at runtime — never bundle).
    compileOnly("com.github.keiyoushi:extensions-lib:18a8e26be2")
    // OkHttp (provided by Mihon at runtime — never bundle).
    compileOnly("com.squareup.okhttp3:okhttp:5.3.2")
    // kotlinx.serialization is NOT provided by Mihon — bundle it.
    implementation("org.jetbrains.kotlinx:kotlinx-serialization-json:1.13.0")
}
