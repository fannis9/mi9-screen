"""End-to-end Linux launch checks. Temporary HOME settings, mock ADB, no device."""
from pathlib import Path
import os, tempfile, subprocess, time, json, urllib.request, urllib.parse, shutil
src=Path(__file__).resolve().parents[1]
with tempfile.TemporaryDirectory() as tmp:
    root=Path(tmp)
    shutil.copy2(src/'Mi9Screen',root/'Mi9Screen')
    def exe(name,data):
        p=root/name
        p.write_text('#!/bin/sh\n'+data)
        p.chmod(0o700)
    exe('gdbus',"""if [ -f locked ];then echo '(true,)';else echo '(false,)';fi""")
    exe('adb','''case "$*" in
    devices) echo "List of devices attached"; [ ! -f plugged ] || echo "$(cat plugged) device";;
    "-d get-serialno") cat plugged;;
    *"dumpsys window policy"*) if [ ! -f phoneLocked ];then echo 'showing=false interactiveState=INTERACTIVE_STATE_AWAKE';fi;;
    *"reverse --list") cat map 2>/dev/null || true;;
    *"reverse --no-rebind"*) echo "usb $5 $6" > map;;
    *"reverse --remove"*) rm -f map;;
    *"pm path"*) echo "package:mock";;
    *"am start"*) echo start >> launches;;
    esac
    exit 0
    ''')
    statefile=root/'mi9screen/panel'
    env=dict(os.environ,XDG_RUNTIME_DIR=tmp,XDG_CONFIG_HOME=tmp,MI9_NO_BROWSER='1',PATH=tmp+':'+os.environ['PATH'])
    (root/'Mi9ScreenConfig').mkdir()
    # Keep executable and XDG_CONFIG_HOME separate.
    env['XDG_CONFIG_HOME']=str(root/'Mi9ScreenConfig')
    config=root/'Mi9ScreenConfig/Mi9Screen'
    config.mkdir()
    (config/'phone').write_text('testphone')
    p=subprocess.Popen(['./Mi9Screen'],cwd=tmp,env=env,stdout=subprocess.DEVNULL)
    def wait(fn,label,timeout=8):
        until=time.monotonic()+timeout
        while time.monotonic()<until:
            if fn():print(label,flush=True);return
            time.sleep(.15)
        raise AssertionError(label)
    try:
        wait(statefile.exists,'instance')
        url=statefile.read_text()
        def state():return json.load(urllib.request.urlopen(url+'state',timeout=2))
        def post(path):urllib.request.urlopen(urllib.request.Request(url+path,b'',headers={'Origin':url.rsplit('/',2)[0]}),timeout=2).close()
        f=root/'plugged'
        f.write_text('wrongphone')
        time.sleep(2)
        assert not state()['active']
        (root/'phoneLocked').touch()
        f.write_text('testphone')
        wait(lambda:'唤醒' in state()['text'],'wait for unlock')
        (root/'phoneLocked').unlink()
        wait(lambda:(root/'launches').exists(),'auto start')
        assert state()['automatic'] and not state()['lan']
        post('stop')
        wait(lambda:not state()['active'],'manual stop')
        time.sleep(2)
        assert state()['held'] and not state()['active']
        f.unlink()
        wait(lambda:not state()['held'],'unplug resets stop latch')
        f.write_text('testphone')
        wait(lambda:state()['active'],'restart on attach')
        (root/'locked').touch()
        wait(lambda:not state()['active'],'desktop lock')
        (root/'locked').unlink()
        wait(lambda:state()['active'],'desktop unlock')
        f.unlink()
        wait(lambda:not state()['active'],'remove unplugged session')
        post('pause')
        f.write_text('testphone')
        time.sleep(2)
        assert state()['paused'] and not state()['active']
        post('resume')
        wait(lambda:state()['active'],'resume')
        post('exit')
        assert p.wait(timeout=8)==0
        assert not statefile.exists() and not (root/'map').exists()
        print('clean exit')
    finally:
        if p.poll() is None:p.terminate();p.wait()
