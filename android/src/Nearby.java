package dev.fannis.mi9screen;

import android.net.nsd.*;
import java.io.*;
import java.net.*;
import java.security.*;
import java.security.spec.MGF1ParameterSpec;
import javax.crypto.Cipher;
import javax.crypto.spec.*;
import static java.nio.charset.StandardCharsets.UTF_8;

// A temporary receiver for the same invitation as the QR. No camera or
// persistent device identifier is needed. The activity confirms before join.
final class Nearby implements NsdManager.RegistrationListener {
    final Main ui;
    final NsdManager manager;
    volatile ServerSocket server;
    volatile boolean closed;
    boolean registered;
    Nearby(Main ui){this.ui=ui;manager=ui.getSystemService(NsdManager.class);}
    void start(){new Thread(this::listen,"Mi9-discovery").start();}
    private void listen(){
        try(ServerSocket listener=new ServerSocket(0,3)){
            server=listener;
            if(closed)return;
            KeyPairGenerator generator=KeyPairGenerator.getInstance("RSA");
            generator.initialize(2048);
            KeyPair keys=generator.generateKeyPair();
            byte[] pub=keys.getPublic().getEncoded();
            String name="Mi9-"+Pairing.tag(pub).substring(0,10);
            NsdServiceInfo info=new NsdServiceInfo();
            info.setServiceName(name);info.setServiceType("_mi9screen._tcp.");info.setPort(listener.getLocalPort());
            ui.runOnUiThread(()->{
                if(closed)return;
                try{manager.registerService(info,NsdManager.PROTOCOL_DNS_SD,this);registered=true;}
                catch(RuntimeException e){failed();}
            });
            while(!closed){
                try(Socket c=listener.accept()){
                    if(!c.getInetAddress().isSiteLocalAddress())continue;
                    c.setSoTimeout(3000);
                    DataOutputStream out=new DataOutputStream(c.getOutputStream());
                    out.writeShort(pub.length);out.write(pub);
                    byte[] packet=new byte[256];new DataInputStream(c.getInputStream()).readFully(packet);
                    Cipher rsa=Cipher.getInstance("RSA/ECB/OAEPPadding");
                    rsa.init(Cipher.DECRYPT_MODE,keys.getPrivate(),new OAEPParameterSpec("SHA-256","MGF1",MGF1ParameterSpec.SHA256,PSource.PSpecified.DEFAULT));
                    String[] p=new String(rsa.doFinal(packet),UTF_8).split(":",-1);
                    if(p.length!=4||!p[0].equals("mi9screen")||!p[1].equals("1")||!Pairing.valid(p[2],p[3])||!p[2].equals(c.getInetAddress().getHostAddress()))continue;
                    ui.runOnUiThread(()->{if(!closed)ui.confirmNearby(p[2],p[3]);});
                    return;
                }catch(Exception ignored){if(listener.isClosed())return;}
            }
        }catch(Exception e){failed();}
    }
    void close(){
        closed=true;
        try{if(server!=null)server.close();}catch(IOException ignored){}
        if(registered)try{manager.unregisterService(this);}catch(RuntimeException ignored){}
        registered=false;
    }
    void failed(){ui.runOnUiThread(()->{if(!closed)ui.stopNearby("无法广播，请改用扫码或手动配对");});}
    public void onServiceRegistered(NsdServiceInfo s){
        ui.runOnUiThread(()->{if(!closed)ui.advertised(s.getServiceName());});
    }
    public void onRegistrationFailed(NsdServiceInfo s,int e){failed();}
    public void onServiceUnregistered(NsdServiceInfo s){}
    public void onUnregistrationFailed(NsdServiceInfo s,int e){}
}
