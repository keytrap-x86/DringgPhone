# Application icon

`dringg.svg` is the editable source: a white rounded handset on a blue gradient.
The mark is original vector artwork, shared with Android's launcher vectors.

Committed exports are ready for normal builds; no image tooling is needed:

- `app-icon.ico`: Windows executable/window icon, at 16, 24, 32, 48, 64, 128 and 256 pixels.
- `app-icon.icns`: macOS bundle icon, including Retina sizes up to 1024 pixels.
- `app-icon.png`: 1024-pixel desktop artwork with transparent rounded corners and padding.
- `app-icon-256.png`: Linux hicolor launcher icon, embedded in the desktop executable.
- `apps/ios/DringgPhone/Assets.xcassets/AppIcon.appiconset`: opaque full-bleed light/dark icons;
  iOS supplies its own corner mask.

To regenerate the exports on Windows using built-in GDI+ (no extra dependencies):

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/generate-app-icons.ps1
```

The exporter reads the SVG's handset path, transform and gradient; it adds desktop
padding/corners and an iOS dark blue variant. If the mark or palette changes, also
update Android's `res/drawable/ic_launcher_foreground.xml` and
`ic_launcher_background.xml`. Android keeps vector layers for adaptive launcher
masks and uses the handset alone for themed icons.

Desktop tray indicators remain status glyphs so registration and call states stay distinguishable.
