"""Opt-in LAN smoke test. Creates an extra output, tests pairing, and exits."""
import http.cookiejar,os,urllib.parse,urllib.request,urllib.error,subprocess,json,time,re
proc=subprocess.Popen(['./Mi9Screen','--manual'],env=dict(os.environ,MI9_NO_BROWSER='1'),stdout=subprocess.PIPE,text=True)
root=proc.stdout.readline().strip().split()[-1]
origin=root.split('/',3)[0]+'//'+root.split('/')[2]
client=urllib.request.build_opener(urllib.request.ProxyHandler({}),urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
def get(url,data=None):
 req=urllib.request.Request(url,headers={'Origin':origin},data=None if data is None else urllib.parse.urlencode(data).encode())
 return client.open(req,timeout=6).read()
def state():return json.loads(get(root+'state'))
try:
 st=state()
 get(root+'start',{'idx':0,'name':st['screens'][0]['Name'],'ip':st['ips'][0]})
 ticket=state()['link']
 assert get(root+'qr').startswith(b'\x89PNG')
 page=get(ticket).decode()
 base=ticket.split('/pair/')[0]+re.search("replace\\('([^']+)'",page)[1]
 assert '局域网' in get(base).decode()
 for _ in range(5):
  if get(base+'frame/0').startswith(b'\xff\xd8'):break
 else:raise ValueError('no frame')
 try:get(ticket)
 except urllib.error.HTTPError as e:assert e.code==410
 else:raise ValueError('replay')
 print('LAN QR, cookie, JPEG, replay OK')
 get(root+'stop',{})
 time.sleep(.8)
 assert not state()['active']
finally:
 try:get(root+'exit',{})
 finally:proc.wait(timeout=10)
