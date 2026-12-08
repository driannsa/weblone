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
        versionCode = 1
        // Mihon derives the extension-lib version from versionName when the
        // tachiyomix.extensionLib float meta-data is absent:
        //   versionName.substringBeforeLast('.').toDoubleOrNull()
        // "1.6" is in Mihon's SUPPORTED_LIB_VERSIONS.
        versionName = "1.6.1"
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
