# Keep the JNI entry points and the callback sinks (called from C++ by name).
-keep class org.dringg.binding.JniBridge { native <methods>; *; }
-keep class org.dringg.binding.NativeEventSink { *; }
-keep class org.dringg.binding.NativeLogSink { *; }
