package dev.fannis.mi9screen;

import android.content.SharedPreferences;
import java.io.*;
import java.net.*;
import java.security.*;
import java.security.cert.CertificateException;
import java.security.cert.X509Certificate;
import java.util.Locale;
import javax.net.ssl.*;
import org.json.JSONObject;
import static java.nio.charset.StandardCharsets.UTF_8;

final class Pairing {
    final String ip,pin,secret,token;
    final boolean remember;
    final SSLSocketFactory sockets;
    static String normalize(String s){return s.toUpperCase(Locale.ROOT).replaceAll("[\\s-]","");}
    static boolean valid(String ip,String code){
        return code.matches("[A-Z2-7]{24}")&&validAddress(ip);
    }
    static boolean validAddress(String ip){
        if(!ip.matches("([0-9]{1,3}[.]){3}[0-9]{1,3}"))return false;
        String[] parts=ip.split("[.]");
        for(String v:parts)if(Integer.parseInt(v)>255||!String.valueOf(Integer.parseInt(v)).equals(v))return false;
        int b=Integer.parseInt(parts[1]);
        return parts[0].equals("10")||parts[0].equals("192")&&b==168||parts[0].equals("172")&&b>=16&&b<=31;
    }
    static String tag(byte[] publicKey)throws CertificateException{
        try{
            byte[] digest=MessageDigest.getInstance("SHA-256").digest(publicKey);
            StringBuilder out=new StringBuilder();
            int bits=0,n=0;
            for(int i=0;i<10;i++){
                bits=(bits<<8)|(digest[i]&255);n+=8;
                while(n>=5){n-=5;out.append("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567".charAt((bits>>>n)&31));}
            }
            return out.toString();
        }catch(GeneralSecurityException e){throw new CertificateException(e);}
    }
    Pairing(String ip,String code,String token,boolean remember)throws GeneralSecurityException{
        if(token.isEmpty()?!valid(ip,code):(!token.matches("[a-f0-9]{40}")||!code.matches("[A-Z2-7]{16}")||!validAddress(ip)))throw new IllegalArgumentException();
        this.ip=ip;pin=code.substring(0,16);secret=code.substring(16);
        this.token=token;this.remember=remember;
        SSLContext context=SSLContext.getInstance("TLS");
        context.init(null,new TrustManager[]{new X509TrustManager(){
            public X509Certificate[] getAcceptedIssuers(){return new X509Certificate[0];}
            public void checkClientTrusted(X509Certificate[] c,String a)throws CertificateException{throw new CertificateException();}
            public void checkServerTrusted(X509Certificate[] c,String a)throws CertificateException{
                if(c==null||c.length==0||!pin.equals(tag(c[0].getPublicKey().getEncoded())))throw new CertificateException("Desktop key mismatch");
                c[0].checkValidity();
            }
        }},null);
        sockets=context.getSocketFactory();
    }
    String base(){return "https://"+ip+":47193/";}
    String savedToken="";
    String join()throws Exception{
        HttpsURLConnection c=(HttpsURLConnection)new URL(base()+"join").openConnection(Proxy.NO_PROXY);
        try{
            c.setSSLSocketFactory(sockets);
            c.setInstanceFollowRedirects(false);c.setConnectTimeout(3500);c.setReadTimeout(4000);
            c.setRequestProperty("X-Mi9","native");c.setRequestProperty("Content-Type","application/json");
            byte[] body=new JSONObject().put("code",token.isEmpty()?secret:"").put("token",token)
                .put("remember",remember).toString().getBytes(UTF_8);
            c.setDoOutput(true);c.setFixedLengthStreamingMode(body.length);
            try(OutputStream o=c.getOutputStream()){o.write(body);}
            if(c.getResponseCode()!=200)throw new IOException("pair");
            ByteArrayOutputStream out=new ByteArrayOutputStream();
            try(InputStream in=c.getInputStream()){
                byte[] buf=new byte[512];int n;
                while((n=in.read(buf))!=-1){if(out.size()+n>1024)throw new IOException();out.write(buf,0,n);}
            }
            JSONObject reply=new JSONObject(out.toString("UTF-8"));
            String path=reply.getString("path");
            if(!path.matches("/[a-f0-9]{40}/"))throw new IOException();
            savedToken=reply.getString("token");
            return base()+path.substring(1);
        }finally{c.disconnect();}
    }
    void save(SharedPreferences prefs){
        if(remember&&savedToken.matches("[a-f0-9]{40}"))
            prefs.edit().putString("ip",ip).putString("pin",pin).putString("token",savedToken).apply();
    }
}
