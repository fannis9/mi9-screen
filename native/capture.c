#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <unistd.h>
#include <jpeglib.h>
#include <pipewire/pipewire.h>
#include <spa/param/video/format-utils.h>
#include <spa/buffer/meta.h>
static int W=1560,H=720;
extern int ARGBScale(const unsigned char*,int,int,int,unsigned char*,int,int,int,int);
static unsigned char scaled[1248*576*4];
static struct pw_stream *stream;
static struct spa_video_info_raw info;
static struct jpeg_compress_struct enc;
static struct jpeg_error_mgr err;
static volatile sig_atomic_t sharp;
static void mode(int s){ sharp=s==SIGUSR1; }
static void packet(int x,int y,unsigned char *jpeg,unsigned long size){
    flockfile(stdout);
    int header[3] = {x,y,(int)size};
    if(fwrite(header,1,sizeof(header),stdout)!=sizeof(header)) exit(1);
    if(size && fwrite(jpeg,1,size,stdout)!=size) exit(1);
    fflush(stdout);funlockfile(stdout);
}
static void jpeg_frame(unsigned char *src,int stride){
    int full=sharp;
            int w=full?W:1248,h=full?H:576;
            if(!full){
                if(ARGBScale(src,stride,W,H,scaled,w*4,w,h,2))return;
                src=scaled;stride=w*4;
            }
            unsigned char *out=NULL;unsigned long len=0;
            jpeg_mem_dest(&enc,&out,&len);
            enc.image_width=w;enc.image_height=h;enc.input_components=4;
            enc.in_color_space=JCS_EXT_BGRX;
            jpeg_set_defaults(&enc);
            jpeg_set_quality(&enc,full?85:77,TRUE);
            jpeg_start_compress(&enc,TRUE);
            while(enc.next_scanline<enc.image_height){
                JSAMPROW row=src+enc.next_scanline*stride;
                jpeg_write_scanlines(&enc,&row,1);
            }
            jpeg_finish_compress(&enc);
            packet(0,0,out,len);free(out);
}
#include "hardware.h"
static void process(void *unused){
    struct pw_buffer *pb;
    while((pb=pw_stream_dequeue_buffer(stream))){
        struct spa_buffer *b=pb->buffer;
        struct spa_meta_cursor *c=spa_buffer_find_meta_data(b,SPA_META_Cursor,sizeof(*c));
        static int lastx=-2,lasty=-2;
        if(c){
            int x=c->id?c->position.x:-1,y=c->id?c->position.y:-1;
            if(x!=lastx || y!=lasty){
                packet(x,y,NULL,0);
                lastx=x;lasty=y;
            }
        }
        struct spa_data *d=b->datas;
        if(d->data && d->chunk->size && info.size.width==W && info.size.height==H){
            int stride=d->chunk->stride;
            if(stride<W*4 || (uint64_t)d->chunk->offset+(uint64_t)stride*(H-1)+W*4>d->maxsize)
                goto next;
            unsigned char *src=(unsigned char*)d->data+d->chunk->offset;
            if(hardware)feed_hw(src,stride);
            else jpeg_frame(src,stride);
        }
next:   pw_stream_queue_buffer(stream,pb);
    }
}
static void param(void *u,uint32_t id,const struct spa_pod *p){
    if(id!=SPA_PARAM_Format||!p)return;
    if(spa_format_video_raw_parse(p,&info)<0)exit(2);
    uint8_t data[1024];
    struct spa_pod_builder b=SPA_POD_BUILDER_INIT(data,sizeof(data));
    const struct spa_pod *params[]={
        spa_pod_builder_add_object(&b,SPA_TYPE_OBJECT_ParamMeta,SPA_PARAM_Meta,
            SPA_PARAM_META_type,SPA_POD_Id(SPA_META_Cursor),
            SPA_PARAM_META_size,SPA_POD_CHOICE_RANGE_Int(65576,40,4194344)),
        spa_pod_builder_add_object(&b,SPA_TYPE_OBJECT_ParamBuffers,SPA_PARAM_Buffers,
            SPA_PARAM_BUFFERS_dataType,SPA_POD_CHOICE_FLAGS_Int(1<<SPA_DATA_MemFd))
    };
    pw_stream_update_params(stream,params,2);
}
static void state(void *data,enum pw_stream_state old,enum pw_stream_state now,const char *error){
    if(now==PW_STREAM_STATE_ERROR || (old>=PW_STREAM_STATE_PAUSED && now==PW_STREAM_STATE_UNCONNECTED)){
        fprintf(stderr,"PipeWire: %s\n",error?error:"closed");exit(1);
    }
}
int main(int argc,char **argv){
    if(argc<2)return 1;
    if(argc>=4 && !strcmp(argv[3],"native")){W=2340;H=1080;}
    pw_init(NULL,NULL);
    signal(SIGUSR1,mode);signal(SIGUSR2,mode);signal(SIGURG,fallback);signal(SIGWINCH,refresh);
    if(argc>=3&&!strcmp(argv[2],"hw"))hardware=init_hw();
    signal(SIGUSR1,mode);signal(SIGUSR2,mode);
    enc.err=jpeg_std_error(&err);jpeg_create_compress(&enc);
    struct pw_main_loop *loop=pw_main_loop_new(NULL);
    if(hardware){
        struct pw_loop *l=pw_main_loop_get_loop(loop);
        struct spa_source *t=pw_loop_add_timer(l,monitor_hw,NULL);
        struct timespec delay={.tv_nsec=100000000};
        pw_loop_update_timer(l,t,&delay,&delay,false);
    }
    static const struct pw_stream_events events={PW_VERSION_STREAM_EVENTS,.process=process,.param_changed=param,.state_changed=state};
    stream=pw_stream_new_simple(pw_main_loop_get_loop(loop),"Mi9 Screen",NULL,&events,NULL);
    uint8_t data[1024];struct spa_pod_builder b=SPA_POD_BUILDER_INIT(data,sizeof(data));
    const struct spa_pod *p=spa_pod_builder_add_object(&b,SPA_TYPE_OBJECT_Format,SPA_PARAM_EnumFormat,
        SPA_FORMAT_mediaType,SPA_POD_Id(SPA_MEDIA_TYPE_video),
        SPA_FORMAT_mediaSubtype,SPA_POD_Id(SPA_MEDIA_SUBTYPE_raw),
        SPA_FORMAT_VIDEO_format,SPA_POD_CHOICE_ENUM_Id(3,SPA_VIDEO_FORMAT_BGRx,SPA_VIDEO_FORMAT_BGRx,SPA_VIDEO_FORMAT_BGRA),
        SPA_FORMAT_VIDEO_size,SPA_POD_Rectangle(&SPA_RECTANGLE(W,H)),
        SPA_FORMAT_VIDEO_framerate,SPA_POD_Fraction(&SPA_FRACTION(0,1)),
        SPA_FORMAT_VIDEO_maxFramerate,SPA_POD_Fraction(&SPA_FRACTION(60,1)));
    if(pw_stream_connect(stream,PW_DIRECTION_INPUT,atoi(argv[1]),PW_STREAM_FLAG_AUTOCONNECT|PW_STREAM_FLAG_MAP_BUFFERS,&p,1)<0)return 1;
    return pw_main_loop_run(loop);
}
