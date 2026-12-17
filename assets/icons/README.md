# Application icon

`app-icon-master.png` (light) and `app-icon-master-dark.png` (dark) are the committed 1024×1024 opaque 24-bit RGB full-bleed masters: a sculpted ceramic-white handset with debossed concentric arcs on satin Dringg Cobalt (`#0E53E3` → `#0841B9` → `#032883`), paired with a matte obsidian (`#0E1116`) and machined anodized-cobalt dark variant for iOS dark appearance.
`dringg.svg` remains the flat vector handset silhouette used for monochrome glyphs (such as Android 13+ themed icons and macOS menu-bar template silhouettes).

Committed exports are ready for normal builds; no image tooling is needed. To regenerate every platform export from the master PNGs on macOS:

```sh
swift scripts/generate-app-icons.swift
```

Committed exports:

- `app-icon.ico`: Windows executable/window icon, at 16, 24, 32, 48, 64, 128 and 256 pixels.
- `app-icon.icns` (mirrored to `apps/desktop-mygo/packaging/macos/app-icon.icns`): macOS bundle icon using Apple HIG continuous-squircle proportions (`824/1024` tile with Dock drop shadow) and Retina sizes up to 1024 pixels.
- `app-icon.png` (mirrored to `apps/desktop-mygo/resources/icon.png`): 1024-pixel cross-platform desktop artwork with continuous squircle corners (`896/1024` tile) for Windows/Linux packaging and tray downscaling.
- `app-icon-256.png`: 256-pixel PNG used by the root README and Linux hicolor launchers.
- `apps/ios/DringgPhone/Assets.xcassets/AppIcon.appiconset`: opaque 24-bit RGB full-bleed light (`AppIcon-1024.png`) and dark (`AppIcon-1024-dark.png`) icons; iOS supplies its own corner mask.
- `apps/android/app/src/main/res/drawable-nodpi/ic_launcher_bg_artwork.png` and `ic_launcher_fg_artwork.png`: 432×432 (`108dp` @ `xxxhdpi`) adaptive icon layers with the foreground emblem sized inside Android's centered `66dp` safe zone; `ic_launcher_foreground.xml` supplies Android 13+ monochrome themed icons.

Desktop tray indicators remain monochrome status glyphs on macOS and downscaled app icons with state badges on Windows/Linux so registration and call states stay distinguishable.
