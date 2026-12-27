"""Temporary test window on the extra virtual monitor. No input outside the pad."""
import gi,sys
gi.require_version('Gtk','4.0')
from gi.repository import Gtk,Gdk,GLib
m=max((m for m in Gdk.Display.get_default().get_monitors() if m.get_connector().startswith('Meta-')),key=lambda m:m.get_geometry().x)
loop=GLib.MainLoop()
w=Gtk.Window(title='Mi9 输入测试')
pad=Gtk.DrawingArea()
def event(*a):
    print(*a,flush=True)
def ready():
    actual=w.get_display().get_monitor_at_surface(w.get_surface())
    if actual.get_connector()==m.get_connector() and w.get_width()==1560:
        event('ready',m.get_connector())
        return False
    return True
click=Gtk.GestureClick()
click.set_button(0)
click.connect('pressed',lambda c,n,x,y:event('press',c.get_current_button(),int(x),int(y)))
click.connect('released',lambda c,n,x,y:event('release',c.get_current_button(),int(x),int(y)))
pad.add_controller(click)
scroll=Gtk.EventControllerScroll.new(Gtk.EventControllerScrollFlags.VERTICAL)
scroll.connect('scroll',lambda c,x,y:event('scroll',y) or True)
pad.add_controller(scroll)
w.set_child(pad)
w.fullscreen_on_monitor(m)
w.present()
GLib.timeout_add(200,ready)
GLib.timeout_add_seconds(12,loop.quit)
loop.run()
