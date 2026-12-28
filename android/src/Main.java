package dev.fannis.mi9screen;

import android.app.Activity;
import android.content.Intent;
import android.graphics.*;
import android.graphics.drawable.GradientDrawable;
import android.os.*;
import android.view.*;
import android.widget.*;

public class Main extends Activity implements SurfaceHolder.Callback {
    static volatile String next;
    private LinearLayout home;
    private CheckBox remember;
    private TextView retry,forget;
    private android.content.SharedPreferences saved;
    private Pairing pair;
    private int attempt;
    private boolean firstOpen=true;
    boolean pairingScreen=true;
    private android.app.AlertDialog manual;
    private Nearby nearby;
    private TextView waitButton;
    private final Runnable expireNearby=()->stopNearby("等待已超时");
    private void waitForPC(){
        if(nearby!=null){stopNearby("已取消等待");return;}
        attempt++;oled.activity();pairingScreen=true;
        nearby=new Nearby(this);waitButton.setText("取消等待");
        info.setText("正在广播…");main.postDelayed(expireNearby,120000);
        nearby.start();
    }
    void advertised(String name){info.setText("在电脑点「查找手机」，选择 "+name.toUpperCase(java.util.Locale.ROOT));}
    void stopNearby(String message){
        main.removeCallbacks(expireNearby);
        if(nearby==null)return;
        nearby.close();nearby=null;waitButton.setText("等待配对");info.setText(message);
    }
    void confirmNearby(String ip,String code){
        stopNearby("收到配对请求");oled.activity();
        manual=new android.app.AlertDialog.Builder(this).setTitle("连接这台电脑？")
            .setMessage("电脑地址  "+ip+"\n仅在你刚刚从这台电脑选中本机编号时确认。")
            .setPositiveButton("连接",(d,w)->join(ip,code,""))
            .setNegativeButton("取消",null).show();
    }
    private void setupHome(){
        saved=getSharedPreferences("wireless",MODE_PRIVATE);
        home=new LinearLayout(this);home.setOrientation(LinearLayout.VERTICAL);home.setGravity(Gravity.CENTER);
        home.setBackground(bg(0xff102334));home.setPadding(dp(24),dp(14),dp(24),dp(12));
        root.addView(home,pos(Gravity.CENTER));
        home.addView(text("Mi9  /  副屏   4.3",21,0xff94f3d6));
        home.addView(text("电脑选择「APK 无线」后扫码，或插入 USB 自动连接",15,Color.WHITE));
        LinearLayout row=new LinearLayout(this);row.setPadding(0,dp(12),0,dp(6));home.addView(row);
        waitButton=button("等待配对",v->waitForPC());row.addView(waitButton);
        row.addView(button("扫码连接",v->scan()));
        row.addView(button("手动配对",v->manualPair()));
        retry=button("重新连接",v->resumePair());row.addView(retry);
        forget=button("忘记电脑",v->{attempt++;saved.edit().clear().apply();idle("已忘记电脑");});
        row.addView(forget);
        remember=new CheckBox(this);remember.setText("记住这台电脑，下次打开自动连接");remember.setChecked(true);
        home.addView(remember);
        home.addView(info);
    }
    private void scan(){
        stopNearby("等待连接");attempt++;pairingScreen=true;
        if(checkSelfPermission(android.Manifest.permission.CAMERA)!=0)
            requestPermissions(new String[]{android.Manifest.permission.CAMERA},43);
        else startActivityForResult(new Intent(this,Scan.class),43);
    }
    public void onRequestPermissionsResult(int code,String[] names,int[] grants){
        super.onRequestPermissionsResult(code,names,grants);
        if(code==43&&url==null){
            if(grants.length>0&&grants[0]==0)scan();
            else idle("无法使用相机，可选择手动配对");
        }
    }
    protected void onActivityResult(int code,int result,Intent data){
        super.onActivityResult(code,result,data);
        if(code==43)firstOpen=false;
        if(code!=43||url!=null||next!=null||result!=RESULT_OK||data==null)return;
        if(data.getStringExtra("qr")==null)return;
        String[] p=data.getStringExtra("qr").split(":",-1);
        if(p.length!=4||!p[0].equals("mi9screen")||!p[1].equals("1")||!Pairing.valid(p[2],p[3])){
            idle("请扫「APK 无线」二维码，浏览器码仅供 Chrome 使用");return;
        }
        join(p[2],p[3],"");
    }
    private void manualPair(){
        stopNearby("等待连接");attempt++;
        LinearLayout box=new LinearLayout(this);box.setOrientation(LinearLayout.VERTICAL);
        box.setPadding(dp(24),0,dp(24),0);
        EditText ip=new EditText(this),code=new EditText(this);
        ip.setHint("电脑 IPv4 地址");ip.setSingleLine();ip.setText(saved.getString("ip",""));
        ip.setKeyListener(android.text.method.DigitsKeyListener.getInstance("0123456789."));
        code.setHint("24 位配对码，可省略短横线");code.setSingleLine();
        code.setInputType(android.text.InputType.TYPE_CLASS_TEXT|android.text.InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD|android.text.InputType.TYPE_TEXT_FLAG_CAP_CHARACTERS|android.text.InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        code.setImeOptions(android.view.inputmethod.EditorInfo.IME_ACTION_DONE|android.view.inputmethod.EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING);
        box.addView(ip);box.addView(code);
        manual=new android.app.AlertDialog.Builder(this).setTitle("手动配对").setView(box)
            .setNegativeButton("取消",null).setPositiveButton("连接",null).show();
        manual.getButton(-1).setOnClickListener(v->{
            String host=ip.getText().toString().trim(),pass=Pairing.normalize(code.getText().toString());
            if(!Pairing.valid(host,pass)){code.setError("请核对内网地址和配对码");code.requestFocus();return;}
            manual.dismiss();join(host,pass,"");
        });
        code.setOnEditorActionListener((v,action,e)->{
            if(action!=android.view.inputmethod.EditorInfo.IME_ACTION_DONE)return false;
            manual.getButton(-1).performClick();return true;
        });
        manual.setOnDismissListener(d->oled.activity());
    }
    private void resumePair(){
        if(saved.contains("token"))join(saved.getString("ip",""),saved.getString("pin",""),saved.getString("token",""));
    }
    private void join(String host,String pass,String token){
        stopNearby("等待连接");pairingScreen=true;int id=++attempt;
        boolean keep=remember.isChecked();
        oled.activity();info.setText("正在验证电脑…");
        new Thread(()->{
            try{
                Pairing p=new Pairing(host,pass,token,keep);
                String target=p.join();
                runOnUiThread(()->{
                    if(id!=attempt||isDestroyed()||isFinishing()||url!=null)return;
                    p.save(saved);disconnect();clearStandby.run();pair=p;url=target;connect();
                });
            }catch(Exception e){
                runOnUiThread(()->{
                    if(id!=attempt||isDestroyed()||isFinishing())return;
                    idle(e instanceof java.io.IOException&&"pair".equals(e.getMessage())?
                        "配对码无效或已使用，请在电脑重新生成":
                        "未能连接，请检查电脑共享、同一局域网及防火墙");
                });
            }
        },"Mi9-pair").start();
    }
    private String url;
    // Keep authenticated standby data only in the current activity and only
    // for the desktop reconnect window. Never persist it to saved state.
    private String standby;
    private long validUntil,clockOffset;
    private final Runnable clearStandby=()->{standby=null;validUntil=0;};
    void remember(Link l,String data,long offset){
        runOnUiThread(()->{
            if(link==l){standby=data;clockOffset=offset;}
        });
    }
    Link link;
    private Oled oled;
    TextView protect;
    private int lastX=-1,lastY=-1;
    FrameLayout root,stage;
    SurfaceView video;
    ImageView still;
    private TextView label,statusBox,info,enable,handle,cursor,quality;
    private boolean sharp;
    private LinearLayout bar;
    private boolean active,drag,longPress,multi,foreground,menuShown;
    private float sx,sy,x,y,scroll;
    private final Handler main=new Handler(Looper.getMainLooper());
    int dp(int x){return Math.round(getResources().getDisplayMetrics().density*x);}
    GradientDrawable bg(int color){
        GradientDrawable d=new GradientDrawable();d.setColor(color);d.setCornerRadius(dp(14));return d;
    }
    TextView text(String s,int size,int color){
        TextView t=new TextView(this);t.setText(s);t.setTextSize(size);
        t.setTextColor(color);t.setGravity(Gravity.CENTER);return t;
    }
    TextView button(String s,View.OnClickListener fn){
        TextView v=text(s,14,0xff94f3d6);
        v.setPadding(dp(14),dp(11),dp(14),dp(11));v.setBackground(bg(0xee183944));
        v.setOnClickListener(fn);return v;
    }
    FrameLayout.LayoutParams pos(int g){return new FrameLayout.LayoutParams(-2,-2,g);}
    public void onCreate(Bundle b){
        super.onCreate(b);
        getWindow().setDecorFitsSystemWindows(false);
        WindowManager.LayoutParams attr=getWindow().getAttributes();
        attr.layoutInDisplayCutoutMode=WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS;
        getWindow().setAttributes(attr);
        root=new FrameLayout(this);root.setBackgroundColor(Color.BLACK);
        stage=new FrameLayout(this);
        root.addView(stage,new FrameLayout.LayoutParams(-1,-1,Gravity.CENTER));
        video=new SurfaceView(this);stage.addView(video);
        still=new ImageView(this);still.setScaleType(ImageView.ScaleType.FIT_XY);stage.addView(still);
        cursor=text("➤",22,Color.WHITE);cursor.setShadowLayer(4,0,0,Color.BLACK);
        cursor.setRotation(-135);cursor.setVisibility(View.GONE);stage.addView(cursor,pos(Gravity.TOP|Gravity.LEFT));
        info=text("",14,0xff94f3d6);setupHome();
        statusBox=text("",18,0xff94f3d6);statusBox.setBackground(bg(0xff102334));
        statusBox.setPadding(dp(24),dp(12),dp(24),dp(12));root.addView(statusBox,pos(Gravity.CENTER));
        bar=new LinearLayout(this);bar.setGravity(Gravity.CENTER);bar.setBackground(bg(0xf411202f));
        bar.setPadding(dp(14),dp(6),dp(6),dp(6));
        label=text("正在连接…",13,Color.WHITE);label.setPadding(0,0,dp(12),0);label.setSingleLine();label.setEllipsize(android.text.TextUtils.TruncateAt.END);
        bar.addView(label,new LinearLayout.LayoutParams(-2,-2,1));
        protect=button("",v->oled.cycle());bar.addView(protect);
        enable=button("开启触控",v->{setActive(!active);showMenu(false);});bar.addView(enable);
        quality=button("切清晰",v->{
            Link l=link;if(l==null)return;
            final boolean target=!sharp;
            l.task(()->{
                try{
                    l.simple(target?"sharp":"fast",l.wireless,"");
                    runOnUiThread(()->{if(link==l){sharp=target;quality.setText(target?"切流畅":"切清晰");}});
                }catch(Exception ignored){}
            });
        });
        quality.setVisibility(View.GONE);bar.addView(quality);
        TextView end=button("关闭副屏",v->stopSession());
        end.setTextColor(0xffffc3b6);bar.addView(end);
        FrameLayout.LayoutParams p=pos(Gravity.TOP|Gravity.CENTER_HORIZONTAL);p.topMargin=dp(12);
        root.addView(bar,p);
        handle=button("触控中",v->showMenu(!menuShown));
        p=pos(Gravity.END|Gravity.TOP);p.rightMargin=dp(26);p.topMargin=dp(16);
        root.addView(handle,p);
        View shade=new View(this);shade.setVisibility(View.GONE);root.addView(shade);
        oled=new Oled(this,main,shade);
        setContentView(root);
        stage.setOnTouchListener((v,e)->gesture(e));
        root.addOnLayoutChangeListener((v,l,t,r,bottom,ol,ot,or,ob)->fit());
        video.getHolder().addCallback(this);
        idle("等待连接");
        accept();
    }
    public boolean dispatchTouchEvent(MotionEvent e){
        return oled.touch(e)||super.dispatchTouchEvent(e);
    }
    public void onWindowFocusChanged(boolean focus){
        super.onWindowFocusChanged(focus);
        if(focus){
            WindowInsetsController c=getWindow().getInsetsController();
            if(c!=null){
                c.setSystemBarsBehavior(WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
                c.hide(WindowInsets.Type.systemBars());
            }
        }else setActive(false);
    }
    void idle(String title){
        setActive(false);showMenu(false);
        oled.lost();
        still.setImageDrawable(new android.graphics.drawable.ColorDrawable(0xff09121b));cursor.setVisibility(View.GONE);
        stopNearby(title);pair=null;home.setVisibility(View.VISIBLE);statusBox.setVisibility(View.GONE);
        retry.setVisibility(saved.contains("token")?View.VISIBLE:View.GONE);
        forget.setVisibility(retry.getVisibility());
        info.setText(saved.contains("ip")?title+"  ·  "+saved.getString("ip",""):title);
    }
    void accept(){
        if(next==null)return;
        stopNearby("等待连接");attempt++;pair=null;if(manual!=null)manual.dismiss();
        disconnect();clearStandby.run();url=next;next=null;connect();
    }
    protected void onDestroy(){main.removeCallbacksAndMessages(null);clearStandby.run();super.onDestroy();}
    protected void onNewIntent(Intent i){
        super.onNewIntent(i);
        if(next!=null)accept();
        else if(url==null&&foreground&&Intent.ACTION_MAIN.equals(i.getAction())){pairingScreen=true;oled.activity();resumePair();}
    }
    protected void onStart(){super.onStart();foreground=true;oled.start();connect();if(firstOpen&&url==null&&(manual==null||!manual.isShowing()))resumePair();firstOpen=false;}
    protected void onPause(){setActive(false);super.onPause();}
    protected void onStop(){firstOpen=url==null;stopNearby("已取消等待");foreground=false;oled.stop();disconnect();super.onStop();}
    public void surfaceCreated(SurfaceHolder h){connect();}
    public void surfaceChanged(SurfaceHolder h,int fmt,int w,int height){}
    public void surfaceDestroyed(SurfaceHolder h){disconnect();}
    void connect(){
        Surface s=video.getHolder().getSurface();
        if(!foreground||url==null||link!=null||!s.isValid())return;
        pairingScreen=false;home.setVisibility(View.GONE);statusBox.setText("正在连接电脑…");statusBox.setVisibility(View.VISIBLE);
        oled.activity();lastX=lastY=-1;
        main.removeCallbacks(clearStandby);
        if(Link.now()>=validUntil)clearStandby.run();
        link=new Link(this,url,s,pair);link.start(standby,clockOffset);
    }
    void disconnect(){
        main.removeCallbacks(showLoss);oled.lost();setActive(false);Link old=link;link=null;
        if(old!=null){
            if(old.ready&&old.healthy()||old.wireless&&old.ready){
                validUntil=Link.now()+55000;
                main.removeCallbacks(clearStandby);main.postDelayed(clearStandby,55000);
            }else clearStandby.run();
            old.close();
        }
        still.setImageDrawable(null);cursor.setVisibility(View.GONE);showMenu(false);
    }
    void stopSession(){
        main.removeCallbacks(showLoss);oled.lost();setActive(false);Link old=link;link=null;url=null;clearStandby.run();
        if(old!=null)old.stop();
        idle("共享已结束");finish();
    }
    public void onBackPressed(){oled.activity();if(url==null){attempt++;finish();}else if(active)setActive(false);else showMenu(true);}
    void fit(){
        if(link==null||link.w<=0||link.h<=0||root.getWidth()==0)return;
        float scale=Math.min(root.getWidth()/(float)link.w,root.getHeight()/(float)link.h);
        int w=Math.round(link.w*scale),h=Math.round(link.h*scale);
        if(stage.getWidth()!=w||stage.getHeight()!=h)
            stage.setLayoutParams(new FrameLayout.LayoutParams(w,h,Gravity.CENTER));
    }
    void config(Link l){runOnUiThread(()->{
        if(l!=link)return;
        fit();statusBox.setVisibility(View.GONE);sharp=false;quality.setText("切清晰");quality.setVisibility(l.hw?View.GONE:View.VISIBLE);
        enable.setVisibility(l.touch?View.VISIBLE:View.GONE);
        label.setText("已连接 · "+l.w+" × "+l.h);showMenu(true);
    });}
    void status(Link l,int frames,String s){runOnUiThread(()->{
        if(l!=link||!l.ready)return;
        main.removeCallbacks(showLoss);label.setText(s);statusBox.setVisibility(View.GONE);oled.report(l,frames);
    });}
    void ended(Link l){runOnUiThread(()->{
        if(l==link){link=null;url=null;clearStandby.run();idle("连接已结束");}
    });}
    private final Runnable showLoss=()->{
        if(link!=null&&!link.ready){
            cursor.setVisibility(View.GONE);
            statusBox.setVisibility(View.VISIBLE);
            showMenu(true);
        }
    };
    void reconnecting(Link l,String msg){runOnUiThread(()->{
        if(link!=l)return;
        setActive(false);label.setText(msg);
        if(msg.startsWith("连接")){
            oled.lost();
            statusBox.setText(msg+"\n等待恢复，或重新插线");
            if(!main.hasCallbacks(showLoss)&&statusBox.getVisibility()!=View.VISIBLE)
                main.postDelayed(showLoss,1500);
        }else showMenu(true);
    });}
    void disable(Link l){runOnUiThread(()->{if(link==l){setActive(false);showMenu(true);}});}
    void jpeg(Link l,Bitmap b){if(link==l){still.setImageBitmap(b);quality.setVisibility(View.VISIBLE);}}
    void cursor(Link l,int x,int y){runOnUiThread(()->{
        if(link!=l)return;
        boolean visible=x>=0&&y>=0&&x<l.w&&y<l.h;
        if(visible&&(x!=lastX||y!=lastY))oled.activity();
        lastX=x;lastY=y;
        cursor.setVisibility(visible?View.VISIBLE:View.GONE);
        cursor.setX(x*(float)stage.getWidth()/l.w-dp(4));
        cursor.setY(y*(float)stage.getHeight()/l.h-dp(8));
    });}
    final Runnable hideHandle=()->handle.setAlpha(0);
    final Runnable hide=()->showMenu(false);
    void showMenu(boolean b){
        main.removeCallbacks(hideHandle);main.removeCallbacks(hide);menuShown=b&&link!=null;
        bar.setVisibility(menuShown?View.VISIBLE:View.GONE);
        handle.setVisibility(active&&!menuShown?View.VISIBLE:View.GONE);
        handle.setAlpha(1);
        if(menuShown)main.postDelayed(hide,3200);
        else if(active&&oled.enabled())main.postDelayed(hideHandle,3200);
    }
    void setActive(boolean on){
        reset();active=on&&link!=null&&link.touch&&link.ready;
        enable.setText(active?"关闭触控":"开启触控");
        handle.setVisibility(active?View.VISIBLE:View.GONE);
    }
    void send(String op,float x,float y,int n){
        Link l=link;if(l==null)return;
        l.send(op,Math.max(0,Math.min(l.w-1,(int)(x*l.w/stage.getWidth()))),
                  Math.max(0,Math.min(l.h-1,(int)(y*l.h/stage.getHeight()))),n);
    }
    final Runnable hold=()->{longPress=true;send("right",sx,sy,0);};
    final Runnable heart=new Runnable(){
        public void run(){if(drag){send("move",x,y,0);main.postDelayed(this,350);}}
    };
    void reset(){
        main.removeCallbacks(hold);main.removeCallbacks(heart);
        if(drag)send("cancel",0,0,0);
        longPress=drag=multi=false;
    }
    boolean gesture(MotionEvent e){
        int a=e.getActionMasked();
        if(!active){if(a==MotionEvent.ACTION_UP&&link!=null)showMenu(!menuShown);return true;}
        x=e.getX();y=e.getY();
        switch(a){
        case MotionEvent.ACTION_DOWN:
            reset();showMenu(false);sx=x;sy=y;main.postDelayed(hold,540);break;
        case MotionEvent.ACTION_POINTER_DOWN:
            reset();multi=true;scroll=(y+e.getY(1))/2;break;
        case MotionEvent.ACTION_MOVE:
            if(multi){
                if(e.getPointerCount()==2){
                    float mid=(y+e.getY(1))/2,step=Math.max(dp(12),stage.getHeight()/20f);
                    int n=Math.max(-4,Math.min(4,(int)((scroll-mid)/step)));
                    if(n!=0){send("scroll",(x+e.getX(1))/2,mid,n);scroll-=n*step;}
                }
            }else if(!longPress){
                if(!drag&&Math.hypot(x-sx,y-sy)>dp(7)){
                    main.removeCallbacks(hold);send("down",sx,sy,0);drag=true;main.postDelayed(heart,350);
                }
                if(drag)send("move",x,y,0);
            }break;
        case MotionEvent.ACTION_UP:
            if(!multi&&!longPress)send(drag?"up":"tap",x,y,0);
            drag=false;reset();break;
        case MotionEvent.ACTION_CANCEL:reset();break;
        }
        return true;
    }
}
