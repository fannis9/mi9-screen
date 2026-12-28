package dev.fannis.mi9screen;

import android.graphics.*;
import android.os.Handler;
import android.view.*;

// All state, including PixelCopy completion, belongs to the activity's UI thread.
final class Oled implements Runnable {
    static final long MINUTE=60000, LOST=10000;
    private final Main ui;
    private final Handler handler;
    private final View shade;
    private final Bitmap sample=Bitmap.createBitmap(96,44,Bitmap.Config.ARGB_8888);
    private int[] before=new int[96*44], after=new int[96*44];
    private boolean baseline,pending,running,online,pressed,consume;
    private int mode,level,step;
    private long last,shiftAt;
    private static final int[][] POS={{0,0},{2,0},{2,2},{0,2},{-2,2},{-2,0},{-2,-2},{0,-2},{2,-2}};

    Oled(Main ui,Handler handler,View shade){
        this.ui=ui;this.handler=handler;this.shade=shade;
        mode=ui.getPreferences(0).getInt("oled",1);
        title();
    }
    boolean enabled(){return mode!=0;}
    private void title(){ui.protect.setText(new String[]{"OLED 关","OLED 标准","OLED 延时"}[mode]);}
    void cycle(){
        mode=(mode+1)%3;
        ui.getPreferences(0).edit().putInt("oled",mode).apply();
        title();move(0);activity();ui.showMenu(true);
    }
    void start(){
        running=true;online=false;baseline=false;activity();move(0);run();
    }
    void stop(){
        running=pressed=consume=online=false;
        handler.removeCallbacks(this);move(0);light(0);
        ui.getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
    }
    void lost(){
        if(online){online=false;last=Link.now();}
        ui.getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
    }
    void report(Link link,int frames){
        if(!running||!link.ready)return;
        if(!online){
            online=true;activity();
            ui.getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        }
        if(!enabled()||frames==0||pending)return;
        // Read decoded pixels, excluding the cursor, menu, translation and shade.
        if(!link.hw){
            if(ui.still.getDrawable() instanceof android.graphics.drawable.BitmapDrawable){
                Bitmap frame=((android.graphics.drawable.BitmapDrawable)ui.still.getDrawable()).getBitmap();
                new Canvas(sample).drawBitmap(frame,null,new Rect(0,0,96,44),null);
                compare();
            }
            return;
        }
        pending=true;
        try{
            PixelCopy.request(ui.video,sample,result->{
                pending=false;
                if(!running||ui.link!=link||!online||!enabled())return;
                if(result==PixelCopy.SUCCESS)compare();
                else activity(); // Prefer uninterrupted playback if sampling fails.
            },handler);
        }catch(IllegalArgumentException e){pending=false;activity();}
    }
    private void compare(){
        sample.getPixels(after,0,96,0,0,96,44);
        int changed=0;
        for(int i=0;i<after.length;i++){
            int a=after[i],b=before[i];
            if(Math.abs(Color.red(a)-Color.red(b))+Math.abs(Color.green(a)-Color.green(b))
                +Math.abs(Color.blue(a)-Color.blue(b))>30)changed++;
        }
        if(!baseline||changed>=8){
            baseline=true;activity();
            int[] tmp=before;before=after;after=tmp;
        }
    }
    void activity(){last=Link.now();light(0);}
    boolean touch(MotionEvent e){
        int action=e.getActionMasked();
        if(action==MotionEvent.ACTION_DOWN){
            consume=level==2;pressed=true;
        }
        boolean eat=consume;
        if(action==MotionEvent.ACTION_UP||action==MotionEvent.ACTION_CANCEL)pressed=consume=false;
        activity();return eat;
    }
    private void light(int target){
        if(level==target)return;
        level=target;
        shade.setBackgroundColor(target==2?Color.BLACK:0xb3000000);
        shade.setVisibility(target==0?View.GONE:View.VISIBLE);
        WindowManager.LayoutParams attr=ui.getWindow().getAttributes();
        attr.screenBrightness=target==2?0.01f:WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE;
        ui.getWindow().setAttributes(attr);
    }
    private void move(int index){
        step=index;shiftAt=Link.now();
        ui.stage.setTranslationX(POS[index][0]);ui.stage.setTranslationY(POS[index][1]);
    }
    public void run(){
        if(!running)return;
        if(enabled()&&!pressed){
            long now=Link.now(),idle=now-last;
            if(online){
                long unit=mode==1?MINUTE:3*MINUTE;
                if(now-shiftAt>=MINUTE)move((step+1)%POS.length);
                light(idle>=10*unit?2:idle>=2*unit?1:0);
            }else if(idle>=(ui.pairingScreen?120000:LOST))light(2);
        }
        handler.postDelayed(this,500);
    }
}
