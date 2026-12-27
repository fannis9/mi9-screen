#!/bin/bash
set -eu
cd "$(dirname "$0")"
inc=${1:-/usr/include}
gcc -O3 -Wall -I"$inc" -I"$inc/x86_64-linux-gnu" -I"$inc/pipewire-0.3" -I"$inc/spa-0.2" -I"$inc/gstreamer-1.0" -I"$inc/glib-2.0" -I"$inc/../lib/x86_64-linux-gnu/glib-2.0/include" native/capture.c -o capture.new -l:libpipewire-0.3.so.0 -l:libjpeg.so.8 -l:libyuv.so.0 -l:libglib-2.0.so.0 -l:libgobject-2.0.so.0 -l:libgstapp-1.0.so.0 -l:libgstreamer-1.0.so.0
mv capture.new capture
