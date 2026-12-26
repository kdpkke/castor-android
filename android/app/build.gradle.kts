import com.google.protobuf.gradle.proto

plugins {
  alias(libs.plugins.protobuf)
  alias(libs.plugins.android.application)
  alias(libs.plugins.compose.compiler)
}

val targetAbi = providers.gradleProperty("castor.abi").orNull
require(targetAbi == null || targetAbi in listOf("arm64-v8a", "x86_64")) {
    "castor.abi must be arm64-v8a or x86_64"
}

android {
    namespace = "com.muratoreware.castorandroid"
    buildToolsVersion = "37.0.0"
    compileSdk { version = release(37) { minorApiLevel = 2 } }
    defaultConfig {
        // The app's identity on Android and Google Play since 2.0.0; 1.x was io.github.stupside.castor.
        applicationId = "com.muratoreware.castorandroid"
        minSdk = 28
        ndk { abiFilters += targetAbi?.let { listOf(it) } ?: listOf("arm64-v8a", "x86_64") }
        targetSdk = 37
        versionCode = 72
        versionName = "2.6.1"
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        manifestPlaceholders["appLabel"] = "@string/app_name"
        // Manual diagnostics need real hardware or an explicitly supplied external URL.
        // Exclude them from Gradle/CI rather than reporting skipped tests as a successful run.
        // One annotation, not a comma-separated notClass list: Gradle excluded only its first class.
        testInstrumentationRunnerArguments["notAnnotation"] = "com.muratoreware.castorandroid.ManualDiagnostic"
    }

    buildTypes {
        debug {
            applicationIdSuffix = ".debug"
            versionNameSuffix = "-test.56"
            manifestPlaceholders["appLabel"] = "Castor (test)"
        }
        release {
            isMinifyEnabled = false
        }
        // The Google Play bundle: the release build without the GitHub updater, which Play does not allow.
        // src/play/AndroidManifest.xml takes the install permission and the updater's receivers out.
        create("play") {
            initWith(getByName("release"))
            matchingFallbacks += "release"
            isMinifyEnabled = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-play.pro")
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    buildFeatures {
      compose = true
      aidl = false
      // The debug log names the build type it was written by.
      buildConfig = true
      shaders = false
    }

    packaging {
      jniLibs.useLegacyPackaging = true
      resources {
        merges += setOf("META-INF/AL2.0", "META-INF/LGPL2.1", "META-INF/LICENSE*", "META-INF/NOTICE*")
      }
    }
}

android.sourceSets {
  named("main") {
    proto { srcDir("../../proto") }
    kotlin.directories.add(rootProject.file("client/build/bufbuild/generated/kotlin").path)
  }
}

val playerAssets = tasks.register<Sync>("playerAssets") {
  from(rootProject.file("../internal/browserstream/assets"))
  into(layout.buildDirectory.dir("generated/playerAssets"))
}
android.sourceSets.named("main") {
  assets.directories.add(layout.buildDirectory.dir("generated/playerAssets").get().asFile.path)
}
tasks.named("preBuild") { dependsOn(playerAssets) }

val playerFixtures = tasks.register<Sync>("playerFixtures") {
  from(rootProject.file("../internal/browserstream/testdata"))
  into(layout.buildDirectory.dir("generated/playerFixtures"))
}
android.sourceSets.named("androidTest") {
  assets.directories.add(layout.buildDirectory.dir("generated/playerFixtures").get().asFile.path)
}
tasks.named("preBuild") { dependsOn(playerFixtures) }

tasks.named("preBuild") { dependsOn(":client:bufGenerate") }

protobuf {
  protoc { artifact = "com.google.protobuf:protoc:${libs.versions.protobuf.get()}" }
  generateProtoTasks { all().configureEach { builtins { create("java") } } }
}

val checkNativeRuntime by tasks.registering {
  val nativeFiles = layout.projectDirectory.dir("src/main/jniLibs")
  val notices = layout.projectDirectory.file("src/main/assets/native-licenses/FFmpeg-GPL3.txt")
  inputs.dir(nativeFiles).optional()
  inputs.file(notices).optional()
  doLast {
    for (abi in listOf("arm64-v8a", "x86_64")) {
      for (name in listOf("libcastor.so", "libffmpeg.so", "libffprobe.so", "libc++_shared.so")) {
        check(nativeFiles.file("$abi/$name").asFile.let { it.isFile && it.length() > 0 }) {
          "Missing $abi/$name. Run android/scripts/build-native.sh for both ABIs before packaging."
        }
      }
    }
    check(notices.asFile.isFile) { "Native license notices are missing. Complete the native build before packaging." }
  }
}

tasks.matching { it.name in setOf("packageDebug", "packageRelease", "packagePlay", "buildPlayPreBundle") }.configureEach {
  dependsOn(checkNativeRuntime)
}

// 2.6.0 was published with an engine built weeks before the fixes it announced. An engine names the commit it was built
// from: for a release, nothing it is made of may differ from that commit.
val checkEngineSource by tasks.registering {
  val repository = rootDir.parentFile
  val engines = listOf("arm64-v8a", "x86_64").map { file("src/main/jniLibs/$it/libcastor.so") }
  val sources = listOf("cmd", "gen", "go.mod", "go.sum", "internal", "services", "third_party", "android/scripts/build-native.sh")
  mustRunAfter(checkNativeRuntime)
  doLast {
    // A source archive has no history to compare with.
    if (!repository.resolve(".git").exists()) return@doLast
    for (engine in engines) {
      val built =
        Regex("vcs\\.revision=([0-9a-f]{40})").find(engine.readBytes().toString(Charsets.ISO_8859_1))?.groupValues?.get(1)
      checkNotNull(built) { "$engine does not say which commit it was built from. Run android/scripts/build-native.sh." }
      val git =
        ProcessBuilder(listOf("git", "diff", "--stat", built, "--") + sources).directory(repository)
          .redirectError(ProcessBuilder.Redirect.DISCARD).start()
      val changed = git.inputStream.bufferedReader().readText().trim()
      check(git.waitFor() == 0 && changed.isEmpty()) {
        "$engine was built from $built, and its sources have changed since. Commit them, then run " +
          "android/scripts/build-native.sh for both ABIs.\n$changed"
      }
    }
  }
}

tasks.matching { it.name in setOf("packageRelease", "packagePlay", "buildPlayPreBundle") }.configureEach {
  dependsOn(checkEngineSource)
}

kotlin {
    jvmToolchain(25)
}

dependencies {
  implementation(libs.geckoview)
  implementation(libs.protobuf.java)
  implementation(libs.protovalidate)
  implementation(libs.connect.okhttp)
  implementation(libs.connect.google.java)
  implementation(libs.okhttp.core)
  val composeBom = platform(libs.androidx.compose.bom)
  implementation(composeBom)
  androidTestImplementation(composeBom)

  // Core Android dependencies
  implementation(libs.androidx.core.ktx)
  implementation(libs.androidx.lifecycle.runtime.ktx)
  implementation(libs.androidx.activity.compose)
  constraints {
    implementation(libs.androidx.fragment) {
      because("CameraX and Play Services request Fragment 1.1.0, which Google Play flags as outdated.")
    }
  }

  // Arch Components
  implementation(libs.androidx.lifecycle.runtime.compose)
  implementation(libs.androidx.lifecycle.viewmodel.compose)

  // Compose
  implementation(libs.androidx.compose.ui)
  implementation(libs.androidx.compose.ui.tooling.preview)
  implementation(libs.androidx.compose.material3)

  // The FCast code scanner: the camera preview and a decoder that needs no Google service.
  implementation(libs.androidx.camera.core)
  implementation(libs.androidx.camera.camera2)
  implementation(libs.androidx.camera.lifecycle)
  implementation(libs.androidx.camera.view)
  implementation(libs.zxing.core)
  // Tooling
  debugImplementation(libs.androidx.compose.ui.tooling)
  // Instrumented tests
  androidTestImplementation(libs.androidx.compose.ui.test.junit4)
  debugImplementation(libs.androidx.compose.ui.test.manifest)

  // Local tests: jUnit, coroutines, Android runner
  testImplementation(libs.junit)
  testImplementation(libs.kotlinx.coroutines.test)
  testImplementation(libs.mockwebserver)
  testImplementation(libs.org.json)

  // Instrumented tests: jUnit rules and runners
  androidTestImplementation(libs.androidx.test.core)
  androidTestImplementation(libs.androidx.test.ext.junit)
  androidTestImplementation(libs.androidx.test.runner)
  androidTestImplementation(libs.androidx.test.espresso.core)
  androidTestImplementation(libs.mockwebserver)
  androidTestImplementation(libs.okhttp.tls)

}
