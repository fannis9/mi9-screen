package dev.fannis.mi9screen;

import android.app.Activity;
import android.content.Intent;
import android.graphics.SurfaceTexture;
import android.hardware.Camera;
import android.os.Bundle;
import android.view.*;
import android.widget.*;
import com.google.zxing.*;
import com.google.zxing.common.HybridBinarizer;
import com.google.zxing.qrcode.QRCodeReader;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

@SuppressWarnings("deprecation")
public final class Scan extends Activity implements TextureView.SurfaceTextureListener {
    private Camera camera;
    private TextureView preview;
    private final ExecutorService worker=Executors.newSingleThreadExecutor();
    public void onCreate(Bundle b){
        super.onCreate(b);
        FrameLayout frame=new FrameLayout(this);
        preview=new TextureView(this);preview.setSurfaceTextureListener(this);frame.addView(preview);
        TextView hint=new TextView(this);hint.setText("对准电脑「APK 无线」二维码     ·     点此取消");
        hint.setGravity(Gravity.CENTER);hint.setTextSize(18);hint.setTextColor(-1);
        hint.setBackgroundColor(0xbb102334);hint.setPadding(28,24,28,24);
        hint.setOnClickListener(v->finish());
        frame.addView(hint,new FrameLayout.LayoutParams(-1,-2,Gravity.BOTTOM));
        setContentView(frame);
    }
    private void open(){
        if(camera!=null||!preview.isAvailable()||isFinishing())return;
        try{
            camera=Camera.open();
            Camera.Parameters p=camera.getParameters();
            Camera.Size best=p.getPreviewSize();
            for(Camera.Size s:p.getSupportedPreviewSizes())
                if(Math.abs(s.width-1280)+Math.abs(s.height-720)<Math.abs(best.width-1280)+Math.abs(best.height-720))best=s;
            p.setPreviewSize(best.width,best.height);
            if(p.getSupportedFocusModes().contains(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE))
                p.setFocusMode(Camera.Parameters.FOCUS_MODE_CONTINUOUS_PICTURE);
            camera.setParameters(p);camera.setPreviewTexture(preview.getSurfaceTexture());
            camera.startPreview();next();
        }catch(Exception e){Toast.makeText(this,"无法打开相机，请手动配对",Toast.LENGTH_LONG).show();finish();}
    }
    private void next(){
        if(camera==null||isFinishing())return;
        camera.setOneShotPreviewCallback((bytes,source)->{
            if(camera!=source)return;
            Camera.Size size=source.getParameters().getPreviewSize();
            worker.execute(()->{
                String text=decode(bytes,size.width,size.height);
                runOnUiThread(()->{
                    if(source!=camera||isFinishing())return;
                    if(text==null){preview.postDelayed(this::next,120);return;}
                    setResult(RESULT_OK,new Intent().putExtra("qr",text));finish();
                });
            });
        });
    }
    static String decode(byte[] y,int width,int height){
        try{
            LuminanceSource source=new PlanarYUVLuminanceSource(y,width,height,0,0,width,height,false);
            return new QRCodeReader().decode(new BinaryBitmap(new HybridBinarizer(source))).getText();
        }catch(ReaderException|RuntimeException e){return null;}
    }
    private void close(){if(camera!=null){camera.release();camera=null;}}
    protected void onPause(){close();super.onPause();}
    protected void onResume(){super.onResume();open();}
    protected void onDestroy(){worker.shutdownNow();super.onDestroy();}
    public void onSurfaceTextureAvailable(SurfaceTexture s,int w,int h){open();}
    public boolean onSurfaceTextureDestroyed(SurfaceTexture s){close();return true;}
    public void onSurfaceTextureSizeChanged(SurfaceTexture s,int w,int h){}
    public void onSurfaceTextureUpdated(SurfaceTexture s){}
}
