package org.aurum.chat;

import android.app.Activity;
import android.content.Context;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.res.Configuration;
import android.os.Bundle;
import android.os.Build;
import android.view.WindowManager;
import android.widget.*;
import java.math.BigDecimal;
import java.math.BigInteger;
import java.util.Locale;
import org.json.JSONObject;
import org.json.JSONArray;

public final class HistoryActivity extends Activity {
    private static final int GOLD=0xffd4b56a,DARK=0xff101012,PANEL=0xff1b1b20;
    private LinearLayout rows; private TextView status; private Button refresh;
    private String address; private boolean loading;
    @Override protected void attachBaseContext(Context base){String lang=base.getSharedPreferences("appearance",MODE_PRIVATE).getString("language","en");if(!lang.equals("it")&&!lang.equals("es"))lang="en";Configuration cfg=new Configuration(base.getResources().getConfiguration());cfg.setLocale(Locale.forLanguageTag(lang));super.attachBaseContext(base.createConfigurationContext(cfg));}
    private int dp(int n){return (int)(n*getResources().getDisplayMetrics().density+.5f);}
    private TextView text(String s,int size,int color){TextView t=new TextView(this);t.setText(s);t.setTextSize(size);t.setTextColor(color);t.setPadding(0,dp(4),0,dp(4));return t;}
    private Button button(int id,Runnable r){Button b=new Button(this);b.setText(id);b.setAllCaps(false);b.setMinimumHeight(dp(48));b.setTextColor(GOLD);b.setOnClickListener(v->r.run());return b;}
    @Override protected void onCreate(Bundle state){super.onCreate(state);getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        address=getIntent().getStringExtra("address");if(!TransferApi.address(address)){finish();return;}
        LinearLayout root=new LinearLayout(this);root.setOrientation(LinearLayout.VERTICAL);root.setPadding(dp(16),dp(8),dp(16),dp(12));root.setBackgroundColor(DARK);
        root.setOnApplyWindowInsetsListener((v,insets)->{if(Build.VERSION.SDK_INT>=30){android.graphics.Insets i=insets.getInsets(android.view.WindowInsets.Type.systemBars()|android.view.WindowInsets.Type.displayCutout());v.setPadding(i.left+dp(16),i.top+dp(8),i.right+dp(16),i.bottom+dp(12));}return insets;});
        root.addView(text(getString(R.string.history_title),25,GOLD));root.addView(text(address,13,0xffdddddd));
        root.addView(button(R.string.back_wallet,()->finish()));refresh=button(R.string.history_refresh,()->load());root.addView(refresh);
        status=text("",14,GOLD);root.addView(status);ScrollView scroll=new ScrollView(this);rows=new LinearLayout(this);rows.setOrientation(LinearLayout.VERTICAL);scroll.addView(rows);root.addView(scroll,new LinearLayout.LayoutParams(-1,0,1));setContentView(root);load();
    }
    private static String aur(String s)throws Exception {return new BigDecimal(new BigInteger(TransferApi.uint(s)),8).toPlainString()+" AUR";}
    private void load(){if(loading)return;loading=true;refresh.setEnabled(false);rows.removeAllViews();status.setText(R.string.history_loading);
        new Thread(()->{try{TransferApi.height();JSONObject data=TransferApi.request("/aurum/v1/history/"+address,null,false);if(!address.equals(data.getString("address"))||!RpcClient.CHAIN.equals(data.getString("chain")))throw new IllegalStateException();String height=TransferApi.uint(data.getString("height"));if(height.equals("0"))throw new IllegalStateException();JSONArray a=data.getJSONArray("rows");if(a.length()>20)throw new IllegalStateException();boolean limited=data.getBoolean("limited");
            java.util.ArrayList<String[]> list=new java.util.ArrayList<>();for(int i=0;i<a.length();i++){JSONObject t=a.getJSONObject(i);String hash=t.getString("hash");if(!hash.matches("[0-9A-F]{64}"))throw new IllegalStateException();String block=TransferApi.uint(t.getString("height"));if(new BigInteger(block).signum()<=0||new BigInteger(block).compareTo(new BigInteger(height))>0)throw new IllegalStateException();int code=t.getInt("code");if(code<0)throw new IllegalStateException();String in=aur(t.getString("received")),out=aur(t.getString("sent")),fee=aur(t.getString("fee"));String date=t.optString("time","");if(!date.isEmpty()){try{date=java.text.DateFormat.getDateTimeInstance().format(java.util.Date.from(java.time.Instant.parse(date)));}catch(Exception ex){date="";}}list.add(new String[]{hash,block,Integer.toString(code),in,out,fee,date});}
            runOnUiThread(()->{if(isDestroyed()||isFinishing())return;loading=false;refresh.setEnabled(true);status.setText(getString(R.string.history_snapshot,height)+(limited?"\n"+getString(R.string.history_limited):"")+(list.isEmpty()?"\n"+getString(R.string.history_empty):""));for(String[] t:list)addRow(t);});
        }catch(Exception e){runOnUiThread(()->{if(isDestroyed()||isFinishing())return;loading=false;refresh.setEnabled(true);status.setText(R.string.history_error);});}},"aurum-history").start();
    }
    private void addRow(String[] t){LinearLayout card=new LinearLayout(this);card.setOrientation(LinearLayout.VERTICAL);card.setBackgroundColor(PANEL);card.setPadding(dp(10),dp(6),dp(10),dp(6));LinearLayout.LayoutParams p=new LinearLayout.LayoutParams(-1,-2);p.bottomMargin=dp(8);rows.addView(card,p);
        card.addView(text(getString(t[2].equals("0")?R.string.history_success:R.string.history_failed)+" · "+getString(R.string.history_block,t[1]),15,t[2].equals("0")?0xff8bdca1:0xfff0a070));if(!t[6].isEmpty())card.addView(text(t[6],13,0xffdddddd));
        card.addView(text(getString(R.string.history_received,t[3]),15,t[3].equals("0.00000000 AUR")?0xffaaaaaa:0xff8bdca1));card.addView(text(getString(R.string.history_sent,t[4]),15,t[4].equals("0.00000000 AUR")?0xffaaaaaa:0xfff0a070));card.addView(text(getString(R.string.history_fee,t[5]),14,GOLD));TextView id=text(t[0],12,0xffdddddd);id.setTextIsSelectable(true);card.addView(id);card.addView(button(R.string.send_copy,()->((ClipboardManager)getSystemService(CLIPBOARD_SERVICE)).setPrimaryClip(ClipData.newPlainText("AURUM TXID",t[0]))));
    }
}
