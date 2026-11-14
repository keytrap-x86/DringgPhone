#!/usr/bin/env python3
"""Minimal FAKE session-bus services for the Linux container checks of dringg-app-platform (tests/linux_dbus.rs).

  org.kde.StatusNotifierWatcher  /StatusNotifierWatcher           RegisterStatusNotifierItem, properties
  org.freedesktop.Notifications  /org/freedesktop/Notifications   GetServerInformation, GetCapabilities, Notify,
                                                                   CloseNotification (+ NotificationClosed), and the
                                                                   test-only org.dringg.FakeNotifications.Invoke(id, key)
                                                                   that emits ActionInvoked like a user click.

Usage: fake_dbus_services.py <log file>   (run inside dbus-run-session; needs python3-dbus + python3-gi)
Every call is appended to the log file, one line each. Test infrastructure only; never shipped.
"""
import sys

import dbus
import dbus.mainloop.glib
import dbus.service
from gi.repository import GLib

dbus.mainloop.glib.DBusGMainLoop(set_as_default=True)
bus = dbus.SessionBus()
log = open(sys.argv[1], "a", buffering=1)


class Watcher(dbus.service.Object):
    def __init__(self):
        self.items = []
        super().__init__(bus, "/StatusNotifierWatcher")

    @dbus.service.method("org.kde.StatusNotifierWatcher", in_signature="s", sender_keyword="sender")
    def RegisterStatusNotifierItem(self, name, sender=None):
        self.items.append(str(name))
        log.write(f"SNI-REGISTER {name} from {sender}\n")

    @dbus.service.method("org.kde.StatusNotifierWatcher", in_signature="s")
    def RegisterStatusNotifierHost(self, name):
        pass

    def props(self):
        return {
            "RegisteredStatusNotifierItems": dbus.Array(self.items, signature="s"),
            "IsStatusNotifierHostRegistered": dbus.Boolean(True),
            "ProtocolVersion": dbus.Int32(0),
        }

    @dbus.service.method(dbus.PROPERTIES_IFACE, in_signature="ss", out_signature="v")
    def Get(self, iface, prop):
        return self.props()[str(prop)]

    @dbus.service.method(dbus.PROPERTIES_IFACE, in_signature="s", out_signature="a{sv}")
    def GetAll(self, iface):
        return self.props()


class Notifications(dbus.service.Object):
    def __init__(self):
        self.next_id = 1
        super().__init__(bus, "/org/freedesktop/Notifications")

    @dbus.service.method("org.freedesktop.Notifications", out_signature="ssss")
    def GetServerInformation(self):
        return ("fake", "dringg-test", "1", "1.2")

    @dbus.service.method("org.freedesktop.Notifications", out_signature="as")
    def GetCapabilities(self):
        return ["actions", "body"]

    @dbus.service.method("org.freedesktop.Notifications", in_signature="susssasa{sv}i", out_signature="u")
    def Notify(self, app, replaces, icon, summary, body, actions, hints, timeout):
        nid = self.next_id
        self.next_id += 1
        urgency = int(hints["urgency"]) if "urgency" in hints else -1
        log.write(
            f"NOTIFY id={nid} app={app} summary={summary} body={body} actions={','.join(actions)} "
            f"urgency={urgency} timeout={timeout} hints={','.join(sorted(str(k) for k in hints.keys()))}\n"
        )
        return dbus.UInt32(nid)

    @dbus.service.method("org.freedesktop.Notifications", in_signature="u")
    def CloseNotification(self, nid):
        log.write(f"CLOSE id={nid}\n")
        self.NotificationClosed(nid, 3)

    @dbus.service.signal("org.freedesktop.Notifications", signature="uu")
    def NotificationClosed(self, nid, reason):
        pass

    @dbus.service.signal("org.freedesktop.Notifications", signature="us")
    def ActionInvoked(self, nid, key):
        pass

    @dbus.service.method("org.dringg.FakeNotifications", in_signature="us")
    def Invoke(self, nid, key):
        log.write(f"INVOKE id={nid} key={key}\n")
        self.ActionInvoked(nid, key)


objects = [Watcher(), Notifications()]
names = [dbus.service.BusName("org.kde.StatusNotifierWatcher", bus), dbus.service.BusName("org.freedesktop.Notifications", bus)]
log.write("READY\n")
GLib.MainLoop().run()
