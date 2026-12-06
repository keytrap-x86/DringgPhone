# Application icon

`app-icon-master.png` (light) and `app-icon-master-dark.png` (dark) are the 1024×1024 opaque full-bleed Liquid Glass masters: a frosted translucent glass handset and sound-wave arcs over an electric cyan-to-cobalt-to-indigo gradient (`#00B4FF` → `#1A6BFF` → `#4B32F5`).
`dringg.svg` remains the flat vector handset silhouette used for monochrome glyphs (such as Android 13+ themed icons and template silhouettes).

Committed exports are ready for normal builds; no image tooling is needed:

- `app-icon.ico`: Windows executable/window icon, at 16, 24, 32, 48, 64, 128 and 256 pixels.
- `app-icon.icns` (mirrored to `apps/desktop-mygo/packaging/macos/app-icon.icns`): macOS bundle icon using Apple HIG continuous-squircle proportions (`824/1024` tile with Dock drop shadow) and Retina sizes up to 1024 pixels.
- `app-icon.png` (mirrored to `apps/desktop-mygo/resources/icon.png`): 1024-pixel cross-platform desktop artwork with continuous squircle corners for Windows/Linux packaging and tray downscaling.
- `app-icon-256.png`: 256-pixel PNG used by the root README and Linux hicolor launchers.
- `apps/ios/DringgPhone/Assets.xcassets/AppIcon.appiconset`: opaque 24-bit RGB full-bleed light (`AppIcon-1024.png`) and dark (`AppIcon-1024-dark.png`) icons; iOS supplies its own corner mask.
- `apps/android/app/src/main/res/drawable-nodpi/ic_launcher_liquid_glass.png`: 432×432 (`108dp` @ `xxxhdpi`) full-bleed adaptive icon layer sized for Android's centered `66dp` safe zone; `ic_launcher_foreground.xml` supplies Android 13+ monochrome themed icons.

Desktop tray indicators remain monochrome status glyphs on macOS and downscaled app icons with state badges on Windows/Linux so registration and call states stay distinguishable.
