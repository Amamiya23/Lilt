// The Kotlin of the native module mobileupdate: an Android library, which mygo
// build adds to the app's Gradle build.
plugins {
    id("com.android.library")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "lilt.internal.mobileupdate"
}

dependencies {
    implementation("androidx.core:core-ktx:1.16.0")
}
