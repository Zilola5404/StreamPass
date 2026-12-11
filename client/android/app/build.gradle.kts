plugins {
    id("com.android.application")
    // The Flutter Gradle Plugin must be applied after the Android and Kotlin Gradle plugins.
    id("dev.flutter.flutter-gradle-plugin")
}

import java.util.Properties

// Release signing (BL-013): prefer key.properties next to this module's android/ folder.
// Never commit key.properties / *.jks / *.keystore (see android/.gitignore).
val keystorePropertiesFile = rootProject.file("key.properties")
val keystoreProperties = Properties()
if (keystorePropertiesFile.exists()) {
    keystorePropertiesFile.inputStream().use { keystoreProperties.load(it) }
}
val releaseStore = keystoreProperties.getProperty("storeFile")
    ?.takeIf { it.isNotBlank() }
    ?.let { rootProject.file(it) }
val releaseSigningReady = releaseStore?.isFile == true &&
    listOf("storePassword", "keyAlias", "keyPassword")
        .all { !keystoreProperties.getProperty(it).isNullOrBlank() }

val requireReleaseKeystore = tasks.register("requireReleaseKeystore") {
    doLast {
        if (!releaseSigningReady) {
            throw GradleException(
                "Android release requires android/key.properties and a valid keystore file. " +
                    "See android/key.properties.example. Use a debug build for local testing.",
            )
        }
    }
}
tasks.matching { it.name == "preReleaseBuild" }.configureEach {
    dependsOn(requireReleaseKeystore)
}

android {
    namespace = "com.streampass.app"
    compileSdk = flutter.compileSdkVersion
    ndkVersion = flutter.ndkVersion

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    defaultConfig {
        applicationId = "com.streampass.app"
        minSdk = flutter.minSdkVersion
        targetSdk = flutter.targetSdkVersion
        versionCode = flutter.versionCode
        versionName = flutter.versionName
    }

    signingConfigs {
        create("release") {
            storeFile = releaseStore
            storePassword = keystoreProperties.getProperty("storePassword")
            keyAlias = keystoreProperties.getProperty("keyAlias")
            keyPassword = keystoreProperties.getProperty("keyPassword")
        }
    }

    buildTypes {
        release {
            signingConfig = signingConfigs.getByName("release")
        }
    }

    packaging {
        jniLibs {
            // Extract .so at install time — avoids INSTALL_FAILED_INVALID_APK on some
            // Android 15+ / OEM devices when bundled native libs (gojni) are involved.
            useLegacyPackaging = true
        }
    }
}

kotlin {
    compilerOptions {
        jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17
    }
}

flutter {
    source = "../.."
}

val goCore = rootProject.file("../go_core")
val mobileSource = rootProject.file("../../vendor-src/mobile")
val localProperties = Properties().apply {
    val file = rootProject.file("local.properties")
    if (file.isFile) file.inputStream().use(::load)
}
val sdkPath = localProperties.getProperty("sdk.dir")
    ?: System.getenv("ANDROID_HOME")
    ?: System.getenv("ANDROID_SDK_ROOT")
val toolsDir = layout.buildDirectory.dir("streampass-go-tools")
val suffix = if (System.getProperty("os.name").startsWith("Windows")) ".exe" else ""
val gobind = toolsDir.map { it.file("gobind$suffix") }
val goMobileInputs = files(goCore.resolve("go.mod"), goCore.resolve("go.sum"), mobileSource)
val compileGoBind = tasks.register<Exec>("compileStreamPassGoBind") {
    workingDir(goCore)
    inputs.files(goMobileInputs)
    outputs.file(gobind)
    commandLine("go", "build", "-o", gobind.get().asFile.absolutePath, "golang.org/x/mobile/cmd/gobind")
    doFirst { toolsDir.get().asFile.mkdirs() }
}
val aar = layout.buildDirectory.file("generated/streampass-core/streampasscore.aar")
val javaHome = File(System.getProperty("java.home"))
val compileGoCore = tasks.register<Exec>("compileStreamPassGoCore") {
    dependsOn(compileGoBind)
    workingDir(goCore)
    inputs.files(goMobileInputs, gobind, fileTree(goCore) { include("**/*.go") })
    inputs.property("ndkVersion", flutter.ndkVersion)
    inputs.property("androidApi", flutter.minSdkVersion)
    outputs.file(aar)
    environment("PATH", listOf(toolsDir.get().asFile.absolutePath, javaHome.resolve("bin").absolutePath,
        System.getenv("PATH").orEmpty()).joinToString(File.pathSeparator))
    environment("JAVA_HOME", javaHome.absolutePath)
    commandLine("go", "run", "golang.org/x/mobile/cmd/gomobile", "bind", "-target=android",
        "-androidapi=${flutter.minSdkVersion}", "-tags=with_gvisor", "-ldflags=-s -w",
        "-o", aar.get().asFile.absolutePath, "./mobile")
    doFirst {
        val sdk = sdkPath ?: throw GradleException("Set sdk.dir or ANDROID_HOME before building the Go core.")
        val ndk = File(sdk, "ndk/${flutter.ndkVersion}")
        if (!ndk.isDirectory) throw GradleException("Install Android NDK ${flutter.ndkVersion} before building the Go core.")
        environment("ANDROID_HOME", sdk)
        environment("ANDROID_NDK_HOME", ndk.absolutePath)
        aar.get().asFile.parentFile.mkdirs()
    }
}

dependencies {
    implementation(files(aar).builtBy(compileGoCore))
}
