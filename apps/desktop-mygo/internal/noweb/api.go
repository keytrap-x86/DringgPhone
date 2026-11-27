package noweb

const (
	mygoPath = "github.com/egoist/mygo"
	uiPath   = mygoPath + "/ui"
)

// The web surface of github.com/egoist/mygo v0.10.0. Read from window.go,
// page.go, webview.go, frontend.go, cookies.go, session.go, protocol.go,
// content_rules.go, auth.go, downloads.go and ui/webview.go. TestAPIIsClassified
// compares this table with the exported API of the release in go.mod, so an
// upgrade that adds a web name fails until the name is classified.
//
// Why each group is here:
//   - the web view and page types, and the functions that make or find one:
//     they ARE the webview (WebView, Page, CallerPage, WebViewAvailable, ...);
//   - WindowOptions.URL and WindowOptions.Page (and the same two fields of
//     FlyoutOptions): a window with a URL or Page options loads a page;
//   - a window WITHOUT Content also loads a page (window.go: a nil Content shows
//     the page), so NewWindow and NewFlyout must be given a literal with a
//     Content field (rule "no-content");
//   - what only a page uses: bindings and the TypeScript client (Bind, BindAs,
//     SetFrontend, GenerateTypeScript), cookies, sessions, content rules,
//     custom URL schemes, navigation, downloads, TLS and auth prompts, the
//     developer tools, background throttling, the DMA-BUF renderer of WebKitGTK,
//     and Application.ClearBrowsingData.
var (
	// Package-level names of the root package.
	rootForbidden = setOf(
		"Page", "PageOptions", "CallerPage", "EvalAs", "EvalError",
		"WebView", "WebViewOptions", "WebViewAvailable",
		"Bind", "BindAs", "SetFrontend", "GenerateTypeScript", "WriteTypeScript",
		"Cookies", "CookiesModule", "Cookie", "CookieFilter", "CookieSameSite",
		"CookieSameSiteLax", "CookieSameSiteNone", "CookieSameSiteStrict",
		"ContentRules", "CompileContentRules",
		"Session", "NewSession", "DefaultSession", "NewEphemeralSession",
		"Protocol", "ProtocolModule",
		"NavigateEvent", "LoadError", "WindowOpenRequest",
		"Download", "DownloadEvent",
		"AuthRequest", "AuthResponse",
		"CertificateError", "ClientCertificate", "ClientCertificateRequest", "ClientCertificateResponse",
		"DevTools", "DevToolsAuto", "DevToolsDisabled", "DevToolsEnabled",
		"BackgroundThrottling", "ThrottlingOn", "ThrottlingOff",
		"DMABUFRenderer", "DMABUFRendererAuto", "DMABUFRendererOff", "DMABUFRendererOn",
	)
	// Package-level names of mygo/ui.
	uiForbidden = setOf("WebView", "NativeWebView")
	// Members "Type.Member" of types whose other members are allowed.
	memberForbidden = setOf(
		"Window.Page", "Window.NewWebView",
		"WindowOptions.URL", "WindowOptions.Page",
		"FlyoutOptions.URL", "FlyoutOptions.Page",
		"Application.ClearBrowsingData", "Application.SetDMABUFRenderer",
		"Event.EmitPage",
		"PluginView.SurfaceWebView", "Tester.WebViewAt",
	)
	// Method names that only mygo.Page has: flagged by name in every file of the
	// module, whatever the receiver looks like to the syntax layer.
	pageMethodNames = setOf("LoadURL", "LoadHTML", "LoadFile", "ClearBrowsingData", "SetDMABUFRenderer", "EmitPage")
	// Selector names flagged only in files that import MyGo, where a value of
	// the root package may be the receiver.
	mygoFileMembers = setOf("Page")
	// Options types whose literal must have a Content field and no URL or Page.
	windowOptionTypes = setOf("WindowOptions", "FlyoutOptions")
	// Constructors that open a window from such options.
	windowConstructors = setOf("NewWindow", "NewFlyout")
	// Packages of MyGo that show or drive a web page.
	webPlugins = setOf("maps", "updater", "automation")
	// The local compatibility module can import the native internal seam. Its
	// access must never become a way around the public web-surface checks.
	internalSurfaceForbidden = setOf("NewWindow", "NewWebView", "PlaceWebViews", "SurfaceWebView", "Page", "Eval", "Capture", "CapturePage", "LoadURL", "LoadHTML", "LoadFile")
)

func setOf(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// ForbiddenRoot, ForbiddenUI and ForbiddenMembers expose the table to the tests.
func ForbiddenRoot() map[string]bool    { return rootForbidden }
func ForbiddenUI() map[string]bool      { return uiForbidden }
func ForbiddenMembers() map[string]bool { return memberForbidden }
