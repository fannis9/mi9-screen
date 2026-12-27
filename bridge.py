"""Mutter session tied to the portable launcher's stdin. stdout is binary."""
import os,signal,subprocess,sys
from pathlib import Path
from gi.repository import GLib,Gio,GLibUnix
bus=Gio.bus_get_sync(Gio.BusType.SESSION,None)
dest='org.gnome.Mutter.ScreenCast'
V=GLib.Variant
loop=GLib.MainLoop()
child=None
remote='org.gnome.Mutter.RemoteDesktop'
rd=None
native='--native' in sys.argv
width,height=(2340,1080) if native else (1560,720)
held=False
buffer=b''
def remote_call(method,params=None):
    return bus.call_sync(remote,rd,remote+'.Session',method,params,None,0,1000,None).unpack()
def button(code,down):
    remote_call('NotifyPointerButton',V('(ib)',(code,down)))
def release():
    global held
    if held:
        button(272,False)
        held=False
def touch(op,x,y,count):
    global held
    if rd is None:return
    if op=='cancel':
        release()
        return
    if not (0<=x<width and 0<=y<height):return
    if op in ('up','move') and not held:return
    remote_call('NotifyPointerMotionAbsolute',V('(sdd)',(stream,x+0.5,y+0.5)))
    if op in ('tap','right','down'):
        release()
        code=273 if op=='right' else 272
        button(code,True)
        held=True
        if op!='down':
            button(code,False)
            held=False
    elif op=='up':release()
    elif op=='scroll' and 0<abs(count)<=4:
        remote_call('NotifyPointerAxisDiscrete',V('(ui)',(0,count)))
def call(path,suffix,method,params=None):
    return bus.call_sync(dest,path,dest+suffix,method,params,None,0,4000,None).unpack()
def quit(*args):
    loop.quit()
    return False
def on_node(*args):
    global child
    try:
        child=subprocess.Popen([Path(__file__).with_name('capture'),str(args[5].unpack()[0])]+['hw' if '--hw' in sys.argv else 'jpeg','native' if native else 'normal'])
    except Exception:
        quit()
        raise
def control(*args):
    global buffer
    data=os.read(0,4096)
    if not data:return quit()
    buffer+=data
    while b'\n' in buffer:
        line,buffer=buffer.split(b'\n',1)
        if line==b'refresh':
            if child:child.send_signal(signal.SIGWINCH)
        elif line==b'jpeg':
            if child:child.send_signal(signal.SIGURG)
        elif line in (b'1',b'0'):
            if child and child.poll() is None:
                child.send_signal(signal.SIGUSR1 if line==b'1' else signal.SIGUSR2)
        else:
            try:
                op,x,y,count=line.decode().split()
                touch(op,int(x),int(y),int(count))
            except (ValueError,GLib.Error) as exc:
                print(exc,file=sys.stderr)
                return quit()
    return True
def alive():
    return True if not child or child.poll() is None else quit()
props={}
if '--touch' in sys.argv:
    rd,=bus.call_sync(remote,'/org/gnome/Mutter/RemoteDesktop',remote,'CreateSession',None,None,0,4000,None).unpack()
    sid,=bus.call_sync(remote,rd,'org.freedesktop.DBus.Properties','Get',V('(ss)',(remote+'.Session','SessionId')),None,0,4000,None).unpack()
    props['remote-desktop-session-id']=V('s',sid)
session,=call('/org/gnome/Mutter/ScreenCast','','CreateSession',V('(a{sv})',(props,)))
try:
    stream,=call(session,'.Session','RecordVirtual',V('(a{sv})',({'cursor-mode':V('u',2),'is-platform':V('b',True)},)))
    bus.signal_subscribe(dest,dest+'.Stream','PipeWireStreamAdded',stream,None,0,on_node)
    bus.signal_subscribe(dest,dest+'.Session','Closed',session,None,0,quit)
    GLib.io_add_watch(0,GLib.PRIORITY_DEFAULT,GLib.IO_IN|GLib.IO_HUP,control)
    GLib.timeout_add(500,alive)
    GLibUnix.signal_add(0,signal.SIGTERM,quit)
    if rd:remote_call('Start')
    else:call(session,'.Session','Start')
    loop.run()
finally:
    if child:
        child.terminate()
        child.wait()
    try:
        if rd:
            try:release()
            finally:remote_call('Stop')
        else:call(session,'.Session','Stop')
    except GLib.Error as exc:
        if not exc.matches(Gio.dbus_error_quark(),Gio.DBusError.UNKNOWN_METHOD):
            print('Session closed:',exc,file=sys.stderr)
