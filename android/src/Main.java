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
    private Link link;
    private FrameLayout root,stage;
    private SurfaceView video;
    private ImageView still;
    private TextView label,info,enable,handle,cursor,quality;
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
        root=new FrameLayout(this);root.setBackgroundColor(0xff09121b);
        stage=new FrameLayout(this);
        root.addView(stage,new FrameLayout.LayoutParams(-1,-1,Gravity.CENTER));
        video=new SurfaceView(this);stage.addView(video);
        still=new ImageView(this);still.setScaleType(ImageView.ScaleType.FIT_XY);stage.addView(still);
        cursor=text("➤",22,Color.WHITE);cursor.setShadowLayer(4,0,0,Color.BLACK);
        cursor.setRotation(-135);cursor.setVisibility(View.GONE);stage.addView(cursor,pos(Gravity.TOP|Gravity.LEFT));
        info=text("",19,0xff8cebd0);info.setLineSpacing(dp(6),1);
        info.setBackground(bg(0xff102334));info.setPadding(dp(38),dp(24),dp(38),dp(24));
        root.addView(info,pos(Gravity.CENTER));
        bar=new LinearLayout(this);bar.setGravity(Gravity.CENTER);bar.setBackground(bg(0xf411202f));
        bar.setPadding(dp(14),dp(6),dp(6),dp(6));
        label=text("正在连接…",13,Color.WHITE);label.setPadding(0,0,dp(12),0);bar.addView(label);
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
        setContentView(root);
        stage.setOnTouchListener((v,e)->gesture(e));
        root.addOnLayoutChangeListener((v,l,t,r,bottom,ol,ot,or,ob)->fit());
        video.getHolder().addCallback(this);
        idle("Mi9  /  副屏");
        accept();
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
        getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        still.setImageDrawable(new android.graphics.drawable.ColorDrawable(0xff09121b));cursor.setVisibility(View.GONE);
        info.setText(title+"\n在电脑端启动 Mi9 Screen 4.1 共享\n连接 USB 数据线，在手机上允许 USB 调试");
        info.setVisibility(View.VISIBLE);
    }
    void accept(){
        if(next==null)return;
        disconnect();clearStandby.run();url=next;next=null;connect();
    }
    protected void onDestroy(){main.removeCallbacksAndMessages(null);clearStandby.run();super.onDestroy();}
    protected void onNewIntent(Intent i){super.onNewIntent(i);accept();}
    protected void onStart(){super.onStart();foreground=true;connect();}
    protected void onPause(){setActive(false);super.onPause();}
    protected void onStop(){foreground=false;disconnect();super.onStop();}
    public void surfaceCreated(SurfaceHolder h){connect();}
    public void surfaceChanged(SurfaceHolder h,int fmt,int w,int height){}
    public void surfaceDestroyed(SurfaceHolder h){disconnect();}
    void connect(){
        Surface s=video.getHolder().getSurface();
        if(!foreground||url==null||link!=null||!s.isValid())return;
        info.setText("正在连接电脑…");info.setVisibility(View.VISIBLE);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        main.removeCallbacks(clearStandby);
        if(Link.now()>=validUntil)clearStandby.run();
        link=new Link(this,url,s);link.start(standby,clockOffset);
    }
    void disconnect(){
        setActive(false);Link old=link;link=null;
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
        setActive(false);Link old=link;link=null;url=null;clearStandby.run();
        if(old!=null)old.stop();
        idle("共享已结束");finish();
    }
    public void onBackPressed(){if(active)setActive(false);else showMenu(true);}
    void fit(){
        if(link==null||link.w<=0||link.h<=0||root.getWidth()==0)return;
        float scale=Math.min(root.getWidth()/(float)link.w,root.getHeight()/(float)link.h);
        int w=Math.round(link.w*scale),h=Math.round(link.h*scale);
        if(stage.getWidth()!=w||stage.getHeight()!=h)
            stage.setLayoutParams(new FrameLayout.LayoutParams(w,h,Gravity.CENTER));
    }
    void config(Link l){runOnUiThread(()->{
        if(l!=link)return;
        fit();info.setVisibility(View.GONE);sharp=false;quality.setText("切清晰");quality.setVisibility(l.hw?View.GONE:View.VISIBLE);
        enable.setVisibility(l.touch?View.VISIBLE:View.GONE);
        label.setText("已连接 · "+l.w+" × "+l.h);showMenu(true);
    });}
    void status(Link l,String s){runOnUiThread(()->{if(l==link){label.setText(s);info.setVisibility(View.GONE);getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);}});}
    void ended(Link l){runOnUiThread(()->{
        if(l==link){link=null;url=null;clearStandby.run();idle("连接已结束");}
    });}
    void reconnecting(Link l,String msg){runOnUiThread(()->{
        if(link==l){setActive(false);if(msg.startsWith("连接")){
                cursor.setVisibility(View.GONE);
                info.setText(msg+"\n等待恢复，或重新插线");
                info.setVisibility(View.VISIBLE);
                getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
            }label.setText(msg);showMenu(true);}
    });}
    void disable(Link l){runOnUiThread(()->{if(link==l){setActive(false);showMenu(true);}});}
    void jpeg(Link l,Bitmap b){if(link==l){still.setImageBitmap(b);quality.setVisibility(View.VISIBLE);}}
    void cursor(Link l,int x,int y){runOnUiThread(()->{
        if(link!=l)return;
        cursor.setVisibility(x<0||y<0||x>=l.w||y>=l.h?View.GONE:View.VISIBLE);
        cursor.setX(x*(float)stage.getWidth()/l.w-dp(4));
        cursor.setY(y*(float)stage.getHeight()/l.h-dp(8));
    });}
    final Runnable hide=()->showMenu(false);
    void showMenu(boolean b){
        main.removeCallbacks(hide);menuShown=b&&link!=null;
        bar.setVisibility(menuShown?View.VISIBLE:View.GONE);
        handle.setVisibility(active&&!menuShown?View.VISIBLE:View.GONE);
        if(menuShown)main.postDelayed(hide,3200);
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
