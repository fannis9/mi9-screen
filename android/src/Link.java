package dev.fannis.mi9screen;

import java.io.*;
import java.net.*;
import java.nio.*;
import java.util.*;
import java.util.concurrent.*;
import java.util.concurrent.atomic.*;
import java.security.SecureRandom;
import javax.crypto.Cipher;
import javax.crypto.spec.*;
import android.os.SystemClock;
import android.util.Log;
import android.view.Surface;
import android.graphics.*;
import org.json.JSONObject;
import static java.nio.charset.StandardCharsets.UTF_8;

final class Link {
    final Main ui;
    final String base,origin,client=id();
    final Surface screen;
    final Pairing pair;
    volatile boolean closed,wireless,boost,dual,hw,touch,ready,returnUSB;
    volatile String codec="",failure="";
    volatile int w,h;
    private String wifi;
    private SecretKeySpec down,up;
    private long offset;
    private volatile int good,bad;
    private volatile long lastGood,usbAfter;
    private volatile double usbTime,wifiTime;
    private volatile Response primary,side;
    private final SecureRandom random=new SecureRandom();
    private final ExecutorService pool=Executors.newCachedThreadPool();
    private final AtomicInteger drawn=new AtomicInteger(),splits=new AtomicInteger(),repairs=new AtomicInteger();
    private final AtomicLong usbBytes=new AtomicLong(),wifiBytes=new AtomicLong(),wait=new AtomicLong();
    private final LinkedHashMap<Integer,byte[]> parts=new LinkedHashMap<>();
    private int move=-1;
    private volatile boolean gotFrame;
    private final AtomicBoolean jpgPending=new AtomicBoolean();

    Link(Main ui,String url,Surface surface,Pairing pair){
        this.pair=pair;
        this.ui=ui;base=url;screen=surface;origin=url.substring(0,url.indexOf('/',8));
    }
    static long now(){return SystemClock.elapsedRealtime();}
    static String id(){return UUID.randomUUID().toString().replace("-","");}
    void task(Runnable r){
        if(!closed)try{pool.execute(r);}catch(RejectedExecutionException ignored){}
    }
    static void sleep(long ms){try{Thread.sleep(ms);}catch(InterruptedException ignored){}}
    void close(){
        closed=true;
        pool.shutdownNow();
        new Thread(()->{Response a=primary,b=side;if(a!=null)a.close();if(b!=null)b.close();}).start();
    }
    void stop(){
        final boolean path=wireless;
        new Thread(()->{try{simple("stop",path,"");}catch(Exception ignored){}}).start();
        close();
    }

    final class Response implements AutoCloseable {
        final HttpURLConnection conn;
        final String request;
        final DataInputStream input;
        final boolean lan;
        long serial;
        Response(String path,boolean lan,String body) throws Exception {
            this.lan=lan;
            request=id();
            conn=(HttpURLConnection)new URL(lan?wifi:base+path).openConnection(Proxy.NO_PROXY);
            if(pair!=null)((javax.net.ssl.HttpsURLConnection)conn).setSSLSocketFactory(pair.sockets);
            conn.setConnectTimeout(pair==null?1000:3000);
            conn.setReadTimeout(path.startsWith("stream")||path.equals("aux")?2700:1100);
            conn.setInstanceFollowRedirects(false);
            conn.setUseCaches(false);
            conn.setRequestProperty("Origin",origin);
            conn.setRequestProperty("Accept-Encoding","identity");
            conn.setRequestProperty("X-Mi9",path.equals("touch")?"touch":"native");
            try{
                if(lan||path.equals("touch")){
                    byte[] out=body.getBytes(UTF_8);
                    if(lan){
                        String op=path.split("[?]")[0];
                        JSONObject msg=new JSONObject().put("ID",request).put("Client",client)
                          .put("At",System.currentTimeMillis()+offset).put("Path",op)
                          .put("Avc",hw).put("Codec",codec).put("Body",op.equals("report")?"":body)
                          .put("Metrics",op.equals("report")?body:"");
                        byte[] nonce=new byte[12];random.nextBytes(nonce);
                        Cipher cipher=Cipher.getInstance("AES/GCM/NoPadding");
                        cipher.init(Cipher.ENCRYPT_MODE,up,new GCMParameterSpec(128,nonce));
                        byte[] sealed=cipher.doFinal(msg.toString().getBytes(UTF_8));
                        out=ByteBuffer.allocate(12+sealed.length).put(nonce).put(sealed).array();
                    }
                    conn.setRequestProperty("Content-Type",lan?"application/octet-stream":"application/json");
                    conn.setDoOutput(true);
                    conn.setFixedLengthStreamingMode(out.length);
                    try(OutputStream o=conn.getOutputStream()){o.write(out);}
                }
                int code=conn.getResponseCode();
                if(code<200||code>=300)throw new IOException("HTTP "+code);
                input=new DataInputStream(new BufferedInputStream(conn.getInputStream(),32768));
            }catch(Exception e){conn.disconnect();throw e;}
        }
        byte[] decrypt(byte[] data) throws Exception{
            if(!lan)return data;
            Cipher cipher=Cipher.getInstance("AES/GCM/NoPadding");
            cipher.init(Cipher.DECRYPT_MODE,down,new GCMParameterSpec(128,data,0,12));
            cipher.updateAAD(request.getBytes(UTF_8));
            return cipher.doFinal(data,12,data.length-12);
        }
        ByteBuffer packet() throws Exception{
            int n=input.readInt();
            if(n<9||n>9000000)throw new IOException("Frame length");
            byte[] b=new byte[n];input.readFully(b);
            (lan||pair!=null?wifiBytes:usbBytes).addAndGet(n+4);
            ByteBuffer p=ByteBuffer.wrap(decrypt(b));
            if(p.getLong(1)!=++serial)throw new IOException("Out of order");
            p.position(9);return p;
        }
        public void close(){conn.disconnect();}
    }
    byte[] simple(String path,boolean lan,String body) throws Exception{
        try(Response r=new Response(path,lan,body)){
            ByteArrayOutputStream out=new ByteArrayOutputStream();
            byte[] tmp=new byte[4096];int n;
            while((n=r.input.read(tmp))!=-1){
                if(out.size()+n>9000000)throw new IOException();
                out.write(tmp,0,n);
            }
            return path.equals("ping")?r.decrypt(out.toByteArray()):out.toByteArray();
        }
    }
    boolean warm(){return good>=2&&bad<2&&now()-lastGood<5600;}
    boolean healthy(){return warm()&&bad==0;}
    void probe(){
        int usbGood=0;
        while(!closed){
            boolean checkUSB=wireless;
            long t=now();
            try{
                if(!"mi9-ready".equals(new String(simple("ping",!checkUSB,""),UTF_8)))throw new IOException();
                if(checkUSB!=wireless)continue;
                if(checkUSB){
                    usbTime=now()-t;
                    if(++usbGood>=3&&now()>=usbAfter){
                        returnUSB=true;Response r=primary;if(r!=null)r.close();
                    }
                }else{
                    usbGood=0;wifiTime=now()-t;
                    if(bad>0||now()-lastGood>5600)good=0;
                    bad=0;lastGood=now();good++;
                }
            }catch(Exception e){
                if(checkUSB){usbGood=0;usbTime=0;}
                else if(++bad>=2){good=0;wifiTime=0;}
            }
            sleep(checkUSB||good==1?700:1900);
        }
    }
    synchronized void pointer(ByteBuffer p){
        String[] a=new String(rest(p),UTF_8).split(" ");
        int n=Integer.parseInt(a[2]);
        if(n>move){move=n;ui.cursor(this,Integer.parseInt(a[0]),Integer.parseInt(a[1]));}
    }
    static byte[] rest(ByteBuffer p){byte[] b=new byte[p.remaining()];p.get(b);return b;}
    void auxiliary(){
        while(!closed){
            if(!ready||!boost||wireless||!healthy()){sleep(250);continue;}
            try(Response r=new Response("aux",true,"")){
                side=r;
                while(!closed&&ready&&boost&&!wireless&&healthy()){
                    ByteBuffer p=r.packet();
                    dual=true;
                    switch(p.get(0)){
                    case 'P':pointer(p);break;
                    case 'B':
                        synchronized(parts){
                            parts.put(p.getInt(),rest(p));
                            if(parts.size()>32)parts.remove(parts.keySet().iterator().next());
                            parts.notifyAll();
                        }
                    }
                }
            }catch(Exception ignored){}finally{side=null;dual=false;}
            sleep(600);
        }
    }
    ByteBuffer join(ByteBuffer p) throws Exception{
        int k=p.getInt(),size=p.getInt();
        long t=now();byte[] b;
        synchronized(parts){
            while((b=parts.remove(k))==null&&side!=null&&!closed){
                long left=28-(now()-t);
                if(left<=0)break;
                parts.wait(left);
            }
        }
        if(b==null){
            b=simple("repair?part="+Integer.toUnsignedString(k),false,"");
            repairs.incrementAndGet();usbBytes.addAndGet(b.length);
        }
        if(size!=p.remaining()+b.length||size>9000000)throw new IOException("Incomplete frame");
        splits.incrementAndGet();wait.addAndGet(now()-t);
        ByteBuffer out=ByteBuffer.allocate(size);out.put(p).put(b);out.flip();return out;
    }
    void reports(){
        long t=now();
        while(!closed){
            sleep(1000);
            long end=now();double dt=Math.max(1,end-t);t=end;
            int frames=drawn.getAndSet(0);
            if(frames>0)gotFrame=true;
            if(!ready||!gotFrame)continue;
            boolean lan=wireless;
            try{
                double fps=frames*1000/dt,u=usbBytes.getAndSet(0)*.008/dt,f=wifiBytes.getAndSet(0)*.008/dt;
                int s=splits.getAndSet(0);
                String m=new JSONObject().put("FPS",fps).put("Mbps",u+f).put("USB",u).put("WiFi",f)
                    .put("USBms",usbTime).put("WiFims",wifiTime).put("Wait",wait.getAndSet(0)/(double)Math.max(1,s))
                    .put("Split",s).put("Repairs",repairs.getAndSet(0)).put("Failure",failure).toString();
                String mode=pair!=null?"Wi-Fi 加密":lan?"Wi-Fi":dual?"USB + Wi-Fi":warm()?"USB · 热备就绪":"USB";
                ui.status(this,frames,String.format(Locale.US,"%s   ·   %s   ·   %.0f FPS   ·   %.1f Mbps",mode,hw?"H.264":"JPEG",fps,u+f));
                long begin=now();
                simple("report?codec="+codec+"&warm="+(warm()?1:0)+"&stats="+URLEncoder.encode(m,"UTF-8"),lan,m);
                if(lan||pair!=null)wifiTime=now()-begin;else usbTime=now()-begin;
            }catch(Exception ignored){}
        }
    }
    static class DecoderError extends Exception {}
    void stream() throws Exception{
        Video video=null;
        long start=now();
        gotFrame=false;drawn.set(0);synchronized(this){move=-1;}
        try(Response r=new Response("stream?avc="+(hw?1:0)+"&client="+client,wireless,"")){
            primary=r;
            while(!closed){
                if(wireless&&returnUSB)return;
                ByteBuffer p=r.packet();
                if(closed)return;
                if(hw&&!gotFrame&&now()-start>4500)throw new DecoderError();
                int kind=p.get(0);
                if(kind=='S'){kind=p.get();p=join(p);}
                switch(kind){
                case 'E':closed=true;return;
                case 'P':pointer(p);break;
                case 'M':boost=p.get()!=0;break;
                case 'J':
                    hw=false;codec="android-jpeg";ready=true;
                    if(jpgPending.compareAndSet(false,true)){
                        byte[] b=rest(p);Bitmap img=BitmapFactory.decodeByteArray(b,0,b.length);
                        ui.runOnUiThread(()->{
                            if(!closed&&img!=null){ui.jpeg(this,img);drawn.incrementAndGet();}
                            jpgPending.set(false);
                        });
                    }
                    break;
                case 'K':case 'D':
                    if(!hw)throw new DecoderError();
                    try{
                        byte[] b=rest(p);
                        if(video==null){
                            if(kind!='K')break;
                            video=new Video(screen,w,h,b,drawn);
                        }
                        video.push(b);
                        codec="android";ready=true;
                    }catch(Exception e){Log.w("Mi9Native","AVC frame",e);throw new DecoderError();}
                    break;
                }
            }
        }finally{
            ready=false;primary=null;
            if(video!=null)video.close();
            Response a=side;if(a!=null)a.close();
        }
    }
    void start(String previous,long oldOffset){
        task(()->{
            try{
                JSONObject cfg;
                try{
                    cfg=new JSONObject(new String(simple("android",false,""),UTF_8));
                    offset=cfg.getLong("clock")-System.currentTimeMillis();
                }catch(IOException e){
                    if(previous==null)throw e;
                    cfg=new JSONObject(previous);offset=oldOffset;wireless=true;
                    usbAfter=now()+2500;
                }
                if(closed)return;
                w=cfg.getInt("w");h=cfg.getInt("h");touch=cfg.getBoolean("touch");hw=cfg.getBoolean("hw");
                JSONObject net=pair==null?cfg.optJSONObject("backup"):null;
                if(net!=null){
                    ui.remember(this,cfg.toString(),offset);
                    wifi=net.getString("url");
                    down=new SecretKeySpec(Base64.getDecoder().decode(net.getString("down")),"AES");
                    up=new SecretKeySpec(Base64.getDecoder().decode(net.getString("up")),"AES");
                    task(this::probe);task(this::auxiliary);
                }
                ui.config(this);task(this::reports);
                int errors=0;long lost=now(),switchAt=0;
                while(!closed&&now()-lost<60000){
                    boolean retry=false,prev=wireless;
                    try{stream();}
                    catch(DecoderError e){
                        retry=true;
                        if(++errors>=2){
                            hw=false;failure="MediaCodec 解码失败";
                            try{simple("jpeg",wireless,"");}catch(Exception ignored){}
                        }
                    }catch(Exception e){
                        if(!closed&&gotFrame)Log.i("Mi9Native","Stream interrupted "+e.getClass().getSimpleName());
                    }
                    if(closed)break;
                    if(gotFrame){lost=now();if(!retry)errors=0;}
                    if(!retry&&net!=null){
                        if(wireless&&returnUSB){wireless=false;good=bad=0;}
                        else if(!wireless&&healthy()){
                            wireless=true;
                            usbAfter=now()+(switchAt!=0&&now()-switchAt<7000?12000:2500);
                        }
                    }
                    if(prev!=wireless)switchAt=now();
                    returnUSB=false;
                    ui.reconnecting(this,retry?(hw?"重试 H.264…":"切换 JPEG…"):(wireless||pair!=null?"连接 Wi-Fi…":"连接 USB…"));
                    sleep(prev!=wireless||retry?100:450);
                }
            }catch(Exception e){Log.w("Mi9Native","Session ended "+e.getClass().getSimpleName());}
            finally{ui.ended(this);if(!closed)close();else pool.shutdownNow();}
        });
    }

    private final ArrayDeque<String> queue=new ArrayDeque<>();
    private boolean sending;
    private int touchNo;
    synchronized void send(String op,int x,int y,int n){
        if(closed||!touch||(!ready&&!op.equals("cancel")))return;
        String data="{\"Op\":\""+op+"\",\"X\":"+x+",\"Y\":"+y+",\"N\":"+n+",\"ID\":\""+client+"-"+(++touchNo)+"\"}";
        if(op.equals("move")&&!queue.isEmpty()&&queue.peekLast().startsWith("{\"Op\":\"move\""))queue.removeLast();
        if(queue.size()>18){queue.clear();queue.add("{\"Op\":\"cancel\"}");ui.disable(this);}
        else queue.add(data);
        if(!sending){sending=true;task(this::pump);}
    }
    void pump(){
        while(!closed){
            String msg;
            synchronized(this){
                msg=queue.poll();
                if(msg==null){sending=false;return;}
            }
            boolean lan=wireless,both=!lan&&dual;
            CountDownLatch ack=new CountDownLatch(1);
            AtomicBoolean ok=new AtomicBoolean();
            AtomicInteger left=new AtomicInteger(both?2:1);
            for(int i=0;i<(both?2:1);i++){
                boolean via=lan||i==1;
                task(()->{
                    try{simple("touch",via,msg);ok.set(true);}catch(Exception ignored){}
                    if(left.decrementAndGet()==0||ok.get())ack.countDown();
                });
            }
            try{ack.await(1200,TimeUnit.MILLISECONDS);}catch(InterruptedException ignored){}
            if(!ok.get()){
                synchronized(this){queue.clear();sending=false;}
                ui.disable(this);return;
            }
        }
    }
}
