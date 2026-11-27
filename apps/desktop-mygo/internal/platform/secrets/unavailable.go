package secrets

import "fmt"

// Linux Secret Service: NOT IMPLEMENTED (needs a D-Bus client; see the package report). These are the literals of the
// items the old app writes (gpui-pre-linux 0.3.12 + oo7 0.6.0 keyring backend), kept so the follow-up implementation
// and a naming test have one source of truth:
//
//	collection  the "default" alias collection (oo7 Service::default_collection; created with label "Default" if absent)
//	label       "zed-github-account"            (read and delete only act on items whose label equals this)
//	attributes  {"url": "<app_id>.sip/<uuid>", "username": "<uuid>"}   (no xdg:schema)
//	secret      the raw password bytes, content type "application/octet-stream" (gpui passes a Vec<u8>: oo7 Secret::blob)
//	create      Collection.CreateItem(props, secret, replace=true) after Service.Unlock([collection])
//	read/delete Collection.SearchItems({"url": url}) -> first item whose Label property == label;
//	            read: Item.Unlock, Item.GetSecret(session);  delete: Item.Delete
const (
	secretServiceLabel        = "zed-github-account"
	secretServiceURLAttr      = "url"
	secretServiceUsernameAttr = "username"
	secretServiceContentType  = "application/octet-stream"
	secretServiceDefaultAlias = "default"
)

// unavailableBackend is a Backend that is not available on this system: every call fails with KindUnavailable.
type unavailableBackend struct{ reason string }

// UnavailableBackend returns a Backend whose every call fails with KindUnavailable and the given reason.
func UnavailableBackend(reason string) Backend { return unavailableBackend{reason: reason} }

func (u unavailableBackend) err() error { return newBackendError(KindUnavailable, u.reason) }

func (u unavailableBackend) Get(string, string) ([]byte, bool, error) { return nil, false, u.err() }
func (u unavailableBackend) Set(string, string, []byte) error         { return u.err() }
func (u unavailableBackend) Delete(string, string) error              { return u.err() }

func unsupportedPlatform(what string) Backend {
	return UnavailableBackend(fmt.Sprintf("no OS credential store backend for %s", what))
}
