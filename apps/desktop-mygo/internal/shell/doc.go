// Package shell holds the pure, window-independent decisions of the application
// shell that are generic enough for DringgPhone: Activation (deferred "show the
// window" requests: second launch, dock click, tray) and ExternalURL (the one
// gate a link passes before it is handed to the system browser).
//
// Launch modes, the close policy and tray state are product logic that belongs
// to the screens; the integrated title bar is not shared code either (see
// docs/conventions.md).
package shell
