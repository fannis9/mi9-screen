import time,sys,subprocess,threading,queue
p=subprocess.Popen(['python3','-B','bridge.py','--touch'],stdin=subprocess.PIPE,stdout=subprocess.PIPE)
events=queue.Queue()
def records(o):
    for line in o:events.put(line.strip())
try:
    assert p.stdout.read(12)
    threading.Thread(target=lambda:p.stdout.read(),daemon=True).start()
    time.sleep(.6)
    pad=subprocess.Popen(['python3','-B','tests/pad.py'],stdout=subprocess.PIPE,text=True)
    threading.Thread(target=records,args=(pad.stdout,),daemon=True).start()
    try:
        ready=events.get(timeout=3)
        print(ready)
        assert ready.startswith('ready') and ready!='ready Meta-0'
        time.sleep(.5)
        for event in ('tap 600 300 0','right 900 400 0','down 500 400 0','move 700 380 0','up 800 360 0','scroll 500 500 1'):
            assert pad.poll() is None
            p.stdin.write((event+'\n').encode());p.stdin.flush();time.sleep(.22)
        while not events.empty():print(events.get())
    finally:pad.terminate();pad.wait()
finally:
    p.stdin.close();p.wait(timeout=4)
