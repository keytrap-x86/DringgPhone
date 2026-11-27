package notify

import (
	"context"
	"errors"

	"github.com/egoist/mygo"
)

// MyGoSurface is the real Surface over mygo.NewNotification. COMPILE-CHECKED ONLY (never run: it would show a
// real notification).
type MyGoSurface struct{}

var _ Surface = MyGoSurface{}

// Supported is mygo.NotificationsSupported (macOS needs a packaged app). On Linux it only checks that a session bus
// can be reached; a missing or broken notification daemon is NOT detected here: Show then fails and the error goes to
// Options.OnError or the Notifier's DroppedErrors counter. Windows: always true.
func (MyGoSurface) Supported() bool { return mygo.NotificationsSupported() }

// Show creates and shows a notification; a notification with the same ID replaces the one still shown.
func (MyGoSurface) Show(ctx context.Context, r Request) error {
	n := mygo.NewNotification(mygo.NotificationOptions{ID: r.ID, Title: r.Title, Body: r.Body, Silent: r.Silent, Group: r.Group})
	if r.OnClick != nil {
		n.OnClick(r.OnClick)
	}
	err := n.ShowContext(ctx)
	if errors.Is(err, mygo.ErrNotificationsDenied) {
		return ErrDenied
	}
	return err
}

// Close removes the notification by id (a throw-away handle with that ID).
func (MyGoSurface) Close(id string) { mygo.NewNotification(mygo.NotificationOptions{ID: id}).Close() }
