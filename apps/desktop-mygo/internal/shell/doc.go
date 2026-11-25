// Package shell holds the pure, window-independent decisions of the application
// shell that are generic enough for DringgPhone: Activation (deferred "show the
// window" requests: second launch, dock click, tray) and ExternalURL (the one
// gate a link passes before it is handed to the system browser).
//
// The rest of the source app's shell (launch modes of the host tray, close
// policy, host-service state and incoming-request attention) is Dringg product
// logic and was not copied; the integrated title bar lives in the source's
// home window, not here (see docs/conventions.md).
package shell
