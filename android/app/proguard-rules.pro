# Keep stack trace line numbers & serialization metadata under R8
-keepattributes *Annotation*, InnerClasses, Signature, SourceFile, LineNumberTable

# kotlinx.serialization models across data.model, data.download, data.remote
-dontnote kotlinx.serialization.AnnotationsKt
-keepclassmembers class kotlinx.serialization.json.** { *** Companion; }
-keepclasseswithmembers class kotlinx.serialization.json.** { kotlinx.serialization.KSerializer serializer(...); }
-if @kotlinx.serialization.Serializable class **
-keepclassmembers class <1> {
    static <1>$Companion Companion;
}
-if @kotlinx.serialization.Serializable class **
-keep class <1>$$serializer { *; }
-keep class in.hxdev.auroraflix.data.model.** { *; }
-keep class in.hxdev.auroraflix.data.download.** { *; }
-keep class in.hxdev.auroraflix.data.remote.** { *; }
-keep class in.hxdev.auroraflix.music.** { *; }

# Media3 ExoPlayer & NextLib FFmpeg software decoder bindings
-keep class androidx.media3.** { *; }
-keep class io.github.anilbeesetti.nextlib.** { *; }
-keepclasseswithmembers class * {
    native <methods>;
}
