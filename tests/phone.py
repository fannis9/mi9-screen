"""Manual opt-in smoke tests for one already authorized USB Android device."""
import subprocess,os,sys,json,re,time,urllib.parse,urllib.request
proc=subprocess.Popen([sys.argv[1],'--manual'],env=dict(os.environ,MI9_NO_BROWSER='1'),stdout=subprocess.PIPE,text=True)
url=proc.stdout.readline().strip().split()[-1]
def rpc(action,data=None):
 req=urllib.request.Request(url+action,headers={'Origin':url.split('/',3)[0]+'//'+url.split('/')[2]},data=None if data is None else urllib.parse.urlencode(data).encode())
 return urllib.request.urlopen(req,timeout=4).read()
def state():return json.loads(rpc('state'))
try:
 st=state()
 lan='--lan' in sys.argv
 rpc('start',{'idx':0,'name':st['screens'][0]['Name'],'ip':st['ips'][0] if lan else ''})
 if lan:
  link=state()['link']
  subprocess.check_call(['adb','shell','am','start','-a','android.intent.action.VIEW','-d',link,'com.android.chrome'],stdout=subprocess.DEVNULL)
 for i in range(18):
  st=state()
  if not st['active']:raise RuntimeError(st['text'])
  if st['frames']>0:
   print('LAN' if lan else 'USB','connected',st['frames']);break
  time.sleep(1)
 else:raise RuntimeError('timeout')
 time.sleep(2)
 print(state()['text'])
finally:
 rpc('exit',{});proc.wait(timeout=12)
