# Use the existing Avahi daemon on GNOME; only browse the Mi9 service type.
import re,sys
from gi.repository import Gio, GLib
bus=Gio.bus_get_sync(Gio.BusType.SYSTEM,None)
loop=GLib.MainLoop()
def call(method,args):
    return bus.call_sync('org.freedesktop.Avahi','/','org.freedesktop.Avahi.Server',
                         method,args,None,0,900,None).unpack()
def notify(bus,sender,path,interface,signal,args):
    if signal!='ItemNew':return
    idx,proto,name,svc,domain,flags=args.unpack()
    if not re.fullmatch('Mi9-[A-Z2-7]{10}',name):return
    try:
        r=call('ResolveService',GLib.Variant('(iisssiu)',(idx,proto,name,svc,domain,0,0)))
        print(name.upper(),r[7],r[8],flush=True)
    except GLib.Error:pass
bus.signal_subscribe('org.freedesktop.Avahi','org.freedesktop.Avahi.ServiceBrowser',
                     None,None,None,0,notify)
call('ServiceBrowserNew',GLib.Variant('(iissu)',(int(sys.argv[1]),0,'_mi9screen._tcp','local',0)))
GLib.timeout_add(1800,loop.quit)
loop.run()
