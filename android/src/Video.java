package dev.fannis.mi9screen;
import android.media.*;
import android.view.Surface;
import android.util.Log;
import java.nio.ByteBuffer;
import java.util.Arrays;
import java.io.IOException;
import java.util.concurrent.atomic.AtomicInteger;

final class Video implements AutoCloseable {
    private final MediaCodec codec;
    private volatile boolean running;
    private final Thread drain;
    private final AtomicInteger frames;
    private long pts;

    // Locate SPS and PPS in an Annex B key frame.
    static ByteBuffer parameter(byte[] data,int type) throws IOException {
        int start=-1;
        for(int i=2;i+1<data.length;i++){
            if(data[i]!=1 || data[i-1]!=0 || data[i-2]!=0)continue;
            int pos=i>=3 && data[i-3]==0?i-3:i-2;
            if(start>=0)return ByteBuffer.wrap(Arrays.copyOfRange(data,start,pos));
            if((data[i+1]&31)==type)start=pos;
        }
        if(start>=0)return ByteBuffer.wrap(Arrays.copyOfRange(data,start,data.length));
        throw new IOException("Missing parameter set");
    }
    Video(Surface surface,int width,int height,byte[] key,AtomicInteger count) throws Exception {
        frames=count;
        MediaFormat fmt=MediaFormat.createVideoFormat("video/avc",width,height);
        fmt.setByteBuffer("csd-0",parameter(key,7));
        fmt.setByteBuffer("csd-1",parameter(key,8));
        fmt.setInteger(MediaFormat.KEY_MAX_INPUT_SIZE,Math.max(1024*1024,key.length*2));
        fmt.setInteger(MediaFormat.KEY_PRIORITY,0);
        codec=MediaCodec.createDecoderByType("video/avc");
        try{
            if(codec.getCodecInfo().getCapabilitiesForType("video/avc").isFeatureSupported("low-latency"))
                fmt.setInteger(MediaFormat.KEY_LOW_LATENCY,1);
            codec.configure(fmt,surface,null,0);
            codec.start();
            Log.i("Mi9Native","Started "+codec.getName()+" "+width+"x"+height);
        }catch(Exception e){codec.release();throw e;}
        running=true;
        drain=new Thread(()->{
            MediaCodec.BufferInfo info=new MediaCodec.BufferInfo();
            try{
                while(running){
                    int i=codec.dequeueOutputBuffer(info,20000);
                    if(i>=0){
                        codec.releaseOutputBuffer(i,true);
                        frames.incrementAndGet();
                    }
                }
            }catch(Exception e){running=false;Log.w("Mi9Native","Decoder stopped",e);}
        },"Mi9-render");
        drain.start();
    }
    void push(byte[] data) throws Exception {
        if(!running)throw new IOException("Decoder stopped");
        int i=codec.dequeueInputBuffer(250000);
        if(i<0)throw new IOException("Decoder busy");
        ByteBuffer buf=codec.getInputBuffer(i);
        buf.clear();buf.put(data);
        codec.queueInputBuffer(i,0,data.length,pts+=16667,0);
    }
    public void close(){
        running=false;
        try{drain.join(300);}catch(InterruptedException ignored){}
        codec.release();
    }
}
