import java.io.File
import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

val keystorePropsFile = rootProject.file("keystore.properties")
val keystoreProps = Properties().apply {
    if (keystorePropsFile.isFile) {
        keystorePropsFile.inputStream().use { load(it) }
    }
}

fun signingProp(envName: String, propName: String): String? =
    System.getenv(envName)?.trim()?.takeIf { it.isNotEmpty() }
        ?: keystoreProps.getProperty(propName)?.trim()?.takeIf { it.isNotEmpty() }

val stableStorePath = signingProp("CC_ANDROID_KEYSTORE_PATH", "storeFile")
val stableStoreFile = stableStorePath?.let { p ->
    val f = File(p)
    if (f.isAbsolute) f else rootProject.file(p)
}?.takeIf { it.isFile }
val stableStorePass = signingProp("CC_ANDROID_KEYSTORE_PASS", "storePassword")
val stableKeyAlias = signingProp("CC_ANDROID_KEY_ALIAS", "keyAlias")
val stableKeyPass = signingProp("CC_ANDROID_KEY_PASS", "keyPassword") ?: stableStorePass
val hasStableSigning = stableStoreFile != null && !stableStorePass.isNullOrEmpty() && !stableKeyAlias.isNullOrEmpty()

android {
    namespace = "com.clipcascade.android"
    compileSdk = 34

    defaultConfig {
        applicationId = "com.clipcascade.android"
        minSdk = 26
        targetSdk = 34
        versionCode = 30
        versionName = "2.10"

        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
    }

    signingConfigs {
        if (hasStableSigning) {
            create("stable") {
                storeFile = stableStoreFile
                storePassword = stableStorePass
                keyAlias = stableKeyAlias
                keyPassword = stableKeyPass
            }
        }
    }

    buildTypes {
        debug {
            if (hasStableSigning) {
                signingConfig = signingConfigs.getByName("stable")
            }
        }
        release {
            isMinifyEnabled = false
            if (hasStableSigning) {
                signingConfig = signingConfigs.getByName("stable")
            }
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro"
            )
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions {
        jvmTarget = "17"
    }
    testOptions {
        unitTests.isIncludeAndroidResources = true
    }
}

dependencies {
    implementation("androidx.core:core-ktx:1.12.0")
    implementation("androidx.appcompat:appcompat:1.6.1")
    implementation("com.google.android.material:material:1.11.0")
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.robolectric:robolectric:4.12.2")

    // Import the gomobile generated engine.aar
    implementation(fileTree(mapOf("dir" to "libs", "include" to listOf("*.aar"))))
}
