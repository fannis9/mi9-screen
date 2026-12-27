// PipeWire BGRx -> NV12 -> VA-API. One complete Annex B access unit per packet.
#include <gst/app/gstappsrc.h>
#include <gst/app/gstappsink.h>
extern int ARGBToNV12(const uint8_t*,int,uint8_t*,int,uint8_t*,int,int,int);
static GstElement *pipeline,*input;
static volatile sig_atomic_t hardware;
static unsigned char recent[2340*1080*4];
static int cached;
static volatile sig_atomic_t refresh_count=6;
static void refresh(int signo){refresh_count=6;}
static void fallback(int signo){hardware=0;}
static GstFlowReturn sample(GstAppSink *sink,gpointer ignored){
    GstSample *s=gst_app_sink_pull_sample(sink);
    if(!s)return GST_FLOW_EOS;
    GstBuffer *buf=gst_sample_get_buffer(s);
    GstMapInfo map;
    if(hardware && gst_buffer_map(buf,&map,GST_MAP_READ)){
        packet(-3,0,map.data,map.size);
        gst_buffer_unmap(buf,&map);
    }
    gst_sample_unref(s);
    return GST_FLOW_OK;
}
static int init_hw(void){
    GError *err=NULL;
    if(!gst_init_check(NULL,NULL,&err))return 0;
    char desc[1024];
    snprintf(desc,sizeof(desc),
        "appsrc name=in format=time is-live=true do-timestamp=true max-buffers=2 leaky-type=downstream "
        "caps=video/x-raw,format=NV12,width=%d,height=%d,framerate=60/1 ! "
        "vah264enc name=encoder key-int-max=18 aud=true b-frames=0 ref-frames=1 bitrate=%d rate-control=cbr ! "
        "video/x-h264,stream-format=byte-stream,alignment=au,profile=constrained-baseline ! "
        "appsink name=out sync=false emit-signals=true",W,H,W==2340?20000:12000);
    pipeline=gst_parse_launch(desc,&err);
    if(err||!pipeline)return 0;
    input=gst_bin_get_by_name(GST_BIN(pipeline),"in");
    GstElement *sink=gst_bin_get_by_name(GST_BIN(pipeline),"out");
    g_signal_connect(sink,"new-sample",G_CALLBACK(sample),NULL);
    return gst_element_set_state(pipeline,GST_STATE_PLAYING)!=GST_STATE_CHANGE_FAILURE;
}
static void feed_hw(unsigned char *src,int stride){
    GstBuffer *buf=gst_buffer_new_allocate(NULL,W*H*3/2,NULL);
    GstMapInfo map;
    if(!gst_buffer_map(buf,&map,GST_MAP_WRITE)){gst_buffer_unref(buf);return;}
    if(src!=recent)for(int y=0;y<H;y++)memcpy(recent+y*W*4,src+y*stride,W*4);
    cached=1;
    ARGBToNV12(src,stride,map.data,W,map.data+W*H,W,W,H);
    gst_buffer_unmap(buf,&map);
    GST_BUFFER_DURATION(buf)=GST_SECOND/60;
    if(gst_app_src_push_buffer(GST_APP_SRC(input),buf)!=GST_FLOW_OK)hardware=0;
}
static void monitor_hw(void *d,uint64_t tick){
    if(!pipeline)return;
    if(hardware){
        GstBus *bus=gst_element_get_bus(pipeline);
        GstMessage *m=gst_bus_pop_filtered(bus,GST_MESSAGE_ERROR|GST_MESSAGE_EOS);
        gst_object_unref(bus);
        if(m){gst_message_unref(m);hardware=0;}
    }
    if(hardware && cached && refresh_count>0){refresh_count--;feed_hw(recent,W*4);}
    if(!hardware){
        gst_element_set_state(pipeline,GST_STATE_NULL);
        pipeline=NULL;
        if(cached)jpeg_frame(recent,W*4);
    }
}
