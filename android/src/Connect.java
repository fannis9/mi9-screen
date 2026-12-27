package dev.fannis.mi9screen;
import android.app.Activity;
import android.os.Bundle;
import android.content.Intent;

// Only the shell or another privileged DUMP holder may supply the USB session.
public class Connect extends Activity {
    public void onCreate(Bundle b) {
        super.onCreate(b);
        String url=getIntent().getStringExtra("session");
        if(url!=null && url.matches("http://127[.]0[.]0[.]1:[0-9]{1,5}/[0-9a-f]{40}/")){
            Main.next=url;
            startActivity(new Intent(this, Main.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP));
        }
        finish();
    }
}
