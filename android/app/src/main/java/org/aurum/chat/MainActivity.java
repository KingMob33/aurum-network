package org.aurum.chat;

import android.app.Activity;
import android.app.AlertDialog;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.content.res.Configuration;
import android.graphics.Bitmap;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import java.util.Locale;
import com.google.zxing.BarcodeFormat;
import com.google.zxing.EncodeHintType;
import com.google.zxing.qrcode.QRCodeWriter;
import com.google.zxing.common.BitMatrix;
import java.util.EnumMap;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.graphics.Color;
import android.text.InputType;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowManager;
import android.webkit.*;
import android.widget.*;
import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import mobile.Mobile;

public final class MainActivity extends Activity {
    private static final int GOLD=0xffd4b56a, DARK=0xff101012, PANEL=0xff1b1b20;
    private static final String ORIGIN="https://appassets.androidplatform.net/";
    private FrameLayout content; private LinearLayout wallet, appHeader; private WebView web; private WalletVault vault;
    private String address="";private boolean starting=false,chatSelected=false,refreshing=false;
    private TextView balance,status,historyWarning;private Button walletTab,chatTab,historyTab,stakeTab;
    private final Handler clock=new Handler(Looper.getMainLooper());
    private boolean foreground=false; private long viewGeneration=0;
    private final Runnable poll=new Runnable(){public void run(){if(foreground && !chatSelected && balance!=null)refresh();if(foreground)updateHistoryWarning();schedule();}};
    private void schedule(){clock.removeCallbacks(poll);if(foreground)clock.postDelayed(poll,15000);}
    @Override protected void attachBaseContext(Context base){
        String lang=base.getSharedPreferences("appearance",Context.MODE_PRIVATE).getString("language","en");
        if(!lang.equals("it")&&!lang.equals("es"))lang="en";
        Configuration cfg=new Configuration(base.getResources().getConfiguration());
        cfg.setLocale(Locale.forLanguageTag(lang));super.attachBaseContext(base.createConfigurationContext(cfg));
    }
    @Override protected void onResume(){super.onResume();foreground=true;if(!chatSelected&&balance!=null)refresh();schedule();}
    @Override protected void onPause(){foreground=false;clock.removeCallbacks(poll);super.onPause();}
    private String tr(int id){return getString(id);}
    private int dp(float v){return (int)(v*getResources().getDisplayMetrics().density+0.5f);}
    private GradientDrawable surface(int color){GradientDrawable d=new GradientDrawable();d.setColor(color);d.setCornerRadius(dp(16));return d;}
    private void language(){String[] codes={"en","it","es"};String current=getSharedPreferences("appearance",MODE_PRIVATE).getString("language","en");int selected=current.equals("it")?1:current.equals("es")?2:0;
        new AlertDialog.Builder(this).setTitle("LANGUAGE").setSingleChoiceItems(new String[]{"English","Italiano","Español"},selected,(d,i)->{if(!getSharedPreferences("appearance",MODE_PRIVATE).edit().putString("language",codes[i]).commit()){notice(tr(R.string.save_failed));return;}d.dismiss();recreate();}).setNegativeButton(tr(R.string.cancel),null).show();}

    @Override public void onCreate(Bundle saved){
        super.onCreate(saved);getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        vault=new WalletVault(getNoBackupFilesDir());
        LinearLayout root=new LinearLayout(this);root.setOrientation(LinearLayout.VERTICAL);root.setBackgroundColor(DARK);
        root.setOnApplyWindowInsetsListener((v,insets)->{if(android.os.Build.VERSION.SDK_INT>=30){android.graphics.Insets i=insets.getInsets(android.view.WindowInsets.Type.systemBars()|android.view.WindowInsets.Type.displayCutout()|android.view.WindowInsets.Type.ime());v.setPadding(i.left,i.top,i.right,i.bottom);}return insets;});
        LinearLayout header=new LinearLayout(this);header.setGravity(android.view.Gravity.CENTER_VERTICAL);header.setPadding(dp(12),dp(4),dp(12),dp(4));
        TextView title=text("AURUM",24,GOLD);title.setTypeface(null,Typeface.BOLD);header.addView(title,new LinearLayout.LayoutParams(0,-2,1));
        Button languageButton=button("LANGUAGE",()->language());languageButton.setContentDescription("LANGUAGE / Lingua / Idioma");header.addView(languageButton);appHeader=header;root.addView(header);
        
        LinearLayout tabs=new LinearLayout(this);
        tabs.setPadding(dp(6),dp(6),dp(6),dp(6));
        tabs.setBackgroundColor(PANEL);

        walletTab=button(tr(R.string.wallet),()->showWallet());
        chatTab=button(tr(R.string.nav_chat),()->showChat());

        stakeTab=button(tr(R.string.nav_stake),()->startActivity(
            new android.content.Intent(this,StakingActivity.class)
            .putExtra("address",address)));

        historyTab=button(tr(R.string.nav_history),()->startActivity(
            new android.content.Intent(this,HistoryActivity.class)
            .putExtra("address",address)));

        for(Button tab:new Button[]{
            walletTab,chatTab,stakeTab,historyTab
        }){
            tab.setTextSize(12);
            tab.setMinWidth(0);
            tab.setMinimumWidth(0);
            tab.setPadding(dp(3),dp(4),dp(3),dp(4));
            tabs.addView(tab,new LinearLayout.LayoutParams(0,-2,1));
        }

        historyWarning=text(tr(R.string.chat_history_warning),14,0xfff0a070);historyWarning.setPadding(dp(12),dp(4),dp(12),dp(4));historyWarning.setVisibility(View.GONE);root.addView(historyWarning);
        content=new FrameLayout(this);root.addView(content,new LinearLayout.LayoutParams(-1,0,1));root.addView(tabs);setContentView(root);showWallet();
    }
    private TextView text(String s,int size,int color){TextView t=new TextView(this);t.setText(s);t.setTextSize(size);t.setTextColor(color);t.setPadding(0,8,0,8);return t;}
    private Button button(String s,Runnable r){Button b=new Button(this);b.setText(s);b.setTextColor(GOLD);b.setAllCaps(false);b.setMinimumHeight(dp(48));b.setOnClickListener(v->r.run());return b;}
    private void attach(View v){content.removeAllViews();if(v.getParent() instanceof ViewGroup)((ViewGroup)v.getParent()).removeView(v);content.addView(v,new FrameLayout.LayoutParams(-1,-1));}
    private void updateHistoryWarning(){if(historyWarning!=null)historyWarning.setVisibility(chatSelected&&Mobile.historyFailed()?View.VISIBLE:View.GONE);}
    private void showWallet(){
        chatSelected=false;if(appHeader!=null)appHeader.setVisibility(View.VISIBLE);updateHistoryWarning();viewGeneration++;balance=null;status=null;wallet=new LinearLayout(this);wallet.setOrientation(LinearLayout.VERTICAL);wallet.setPadding(dp(16),dp(8),dp(16),dp(20));ScrollView sc=new ScrollView(this);sc.addView(wallet);attach(sc);
        wallet.addView(text(tr(R.string.devnet),14,GOLD));
        chatTab.setEnabled(vault.exists());
        stakeTab.setEnabled(false);
        historyTab.setEnabled(false);
        if(!vault.exists()){
            wallet.addView(text(tr(R.string.create_wallet),25,Color.WHITE));wallet.addView(text(tr(R.string.backup_warning),16,Color.LTGRAY));
            wallet.addView(button(tr(R.string.create),()->create()));wallet.addView(button(tr(R.string.restore_wallet),()->restore()));return;
        }
        try{address=Mobile.walletAddress(vault.load());}catch(Exception e){wallet.addView(text(tr(R.string.unavailable),16,GOLD));chatTab.setEnabled(false);return;}
        
        stakeTab.setEnabled(true);
        historyTab.setEnabled(true);

        LinearLayout card=new LinearLayout(this);
        card.setOrientation(LinearLayout.VERTICAL);

        GradientDrawable goldCard=surface(0xff211c14);
        goldCard.setStroke(dp(1),0xff685536);

        card.setBackground(goldCard);
        card.setPadding(dp(20),dp(18),dp(20),dp(18));

        LinearLayout.LayoutParams cp=
            new LinearLayout.LayoutParams(-1,-2);

        cp.bottomMargin=dp(16);
        wallet.addView(card,cp);

        card.addView(text(
            tr(R.string.available),13,0xffc1b69f));

        balance=text("\u2014 AUR",32,GOLD);
        balance.setTypeface(null,Typeface.BOLD);
        card.addView(balance);

        status=text(
            tr(R.string.not_checked),13,Color.LTGRAY);

        card.addView(status);

        wallet.addView(text(
            tr(R.string.receive_address),14,GOLD));

        TextView addr=text(address,14,Color.WHITE);
        addr.setTextIsSelectable(true);
        wallet.addView(addr);

        walletRow(
            button(tr(R.string.send_title),()->startActivity(
                new android.content.Intent(this,SendActivity.class))),
            button(tr(R.string.receive_qr),()->showQr())
        );

        walletRow(
            button(tr(R.string.copy_address),()->{
                ((ClipboardManager)getSystemService(
                    Context.CLIPBOARD_SERVICE))
                    .setPrimaryClip(
                        ClipData.newPlainText(
                            "AURUM public address",address));

                Toast.makeText(
                    this,tr(R.string.copied),
                    Toast.LENGTH_SHORT).show();
            }),
            button(tr(R.string.refresh),()->refresh())
        );

        LinearLayout network=new LinearLayout(this);
        network.setOrientation(LinearLayout.VERTICAL);
        network.setBackground(surface(PANEL));
        network.setPadding(dp(16),dp(12),dp(16),dp(12));

        LinearLayout.LayoutParams np=
            new LinearLayout.LayoutParams(-1,-2);

        np.topMargin=dp(12);
        wallet.addView(network,np);

        network.addView(text(
            "AURUM NETWORK",16,GOLD));

        network.addView(text(
            "1,000,000 AUR",22,Color.WHITE));

        network.addView(text(
            tr(R.string.supply_cap),12,Color.LTGRAY));

        network.addView(text(
            "25%",22,GOLD));

        network.addView(text(
            tr(R.string.fee_burn),12,Color.LTGRAY));

        wallet.addView(button(
            tr(R.string.rpc_settings),()->settings()));

        wallet.addView(text(
            tr(R.string.limitations),13,Color.LTGRAY));

        if(foreground){refresh();schedule();}
    }

    private void walletRow(Button left,Button right){
        LinearLayout row=new LinearLayout(this);

        for(Button b:new Button[]{left,right}){
            b.setTextSize(13);
            b.setMinimumWidth(0);
            b.setMinWidth(0);

            LinearLayout.LayoutParams p=
                new LinearLayout.LayoutParams(0,-2,1);

            p.setMargins(dp(3),dp(4),dp(3),dp(4));
            row.addView(b,p);
        }

        wallet.addView(row);
    }

    private void showQr(){try{
        final String a=address;if(!a.matches("aur1[qpzry9x8gf2tvdw0s3jn54khce6mua7l]{38}"))throw new IllegalArgumentException();
        EnumMap<EncodeHintType,Object> hints=new EnumMap<>(EncodeHintType.class);hints.put(EncodeHintType.MARGIN,4);
        BitMatrix matrix=new QRCodeWriter().encode(a,BarcodeFormat.QR_CODE,512,512,hints);int[] pixels=new int[512*512];
        for(int y=0;y<512;y++)for(int x=0;x<512;x++)pixels[y*512+x]=matrix.get(x,y)?Color.BLACK:Color.WHITE;
        Bitmap bitmap=Bitmap.createBitmap(pixels,512,512,Bitmap.Config.ARGB_8888);
        LinearLayout layout=new LinearLayout(this);layout.setOrientation(LinearLayout.VERTICAL);layout.setPadding(dp(16),dp(8),dp(16),dp(8));
        ImageView image=new ImageView(this);image.setImageBitmap(bitmap);image.setScaleType(ImageView.ScaleType.FIT_CENTER);image.setContentDescription(tr(R.string.receive_qr));layout.addView(image,new LinearLayout.LayoutParams(-1,dp(250)));
        TextView label=text(a,14,Color.WHITE);label.setTextIsSelectable(true);layout.addView(label);
        new AlertDialog.Builder(this).setTitle(tr(R.string.receive_qr)).setView(layout).setPositiveButton("OK",null).setNeutralButton(tr(R.string.copy_address),(d,i)->{((ClipboardManager)getSystemService(Context.CLIPBOARD_SERVICE)).setPrimaryClip(ClipData.newPlainText("AURUM public address",a));}).show();
    }catch(Exception ex){notice(tr(R.string.qr_failed));}}

    private void secure(AlertDialog dialog){if(dialog.getWindow()!=null)dialog.getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);dialog.show();}
    private void create(){try{
        String words=Mobile.newMnemonic();TextView t=text(words,19,Color.WHITE);t.setPadding(24,16,24,16);
        secure(new AlertDialog.Builder(this).setTitle(tr(R.string.write_words)).setView(t).setMessage(tr(R.string.never_photo)).setNegativeButton(tr(R.string.cancel),null).setPositiveButton(tr(R.string.written),(d,x)->confirmBackup(words)).create());
    }catch(Exception e){notice(tr(R.string.generate_failed));}}
    private EditText mnemonicInput(){EditText e=new EditText(this);e.setInputType(InputType.TYPE_CLASS_TEXT|InputType.TYPE_TEXT_FLAG_MULTI_LINE|InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS|InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD);e.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO);e.setSaveEnabled(false);e.setImeOptions(e.getImeOptions()|android.view.inputmethod.EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING);e.setHint(tr(R.string.words_order));return e;}
    private String normalized(String s){return s.trim().replaceAll("\\s+"," ");}
    private void confirmBackup(String words){EditText e=mnemonicInput();secure(new AlertDialog.Builder(this).setTitle(tr(R.string.confirm_backup)).setMessage(tr(R.string.enter_words)).setView(e).setNegativeButton(tr(R.string.cancel),null).setPositiveButton(tr(R.string.confirm),(d,x)->{String v=normalized(e.getText().toString());e.setText("");if(!words.equals(v)){notice(tr(R.string.mismatch));return;}saveWallet(words);}).create());}
    private void restore(){EditText e=mnemonicInput();secure(new AlertDialog.Builder(this).setTitle(tr(R.string.restore_only)).setMessage(tr(R.string.path_warning)).setView(e).setNegativeButton(tr(R.string.cancel),null).setPositiveButton(tr(R.string.restore),(d,x)->{String words=normalized(e.getText().toString());e.setText("");try{String a=Mobile.walletAddress(words);new AlertDialog.Builder(this).setTitle(tr(R.string.confirm_address)).setMessage(a).setNegativeButton(tr(R.string.cancel),null).setPositiveButton(tr(R.string.save),(q,y)->saveWallet(words)).show();}catch(Exception ex){notice(tr(R.string.invalid_words));}}).create());}
    private void saveWallet(String words){try{Mobile.walletAddress(words);vault.save(words);showWallet();}catch(Exception e){notice(tr(R.string.save_wallet_failed));}}
    private void notice(String s){new AlertDialog.Builder(this).setMessage(s).setPositiveButton("OK",null).show();}
    private android.content.SharedPreferences prefs(){return getSharedPreferences("network",MODE_PRIVATE);}
    private void settings(){LinearLayout form=new LinearLayout(this);form.setOrientation(LinearLayout.VERTICAL);form.setPadding(24,8,24,8);EditText rpc=new EditText(this),rest=new EditText(this);for(EditText e:new EditText[]{rpc,rest})e.setInputType(InputType.TYPE_CLASS_TEXT|InputType.TYPE_TEXT_VARIATION_URI);rpc.setHint(tr(R.string.rpc_hint));rest.setHint(tr(R.string.rest_hint));rpc.setText(prefs().getString("rpc",TransferApi.BASE));rest.setText(prefs().getString("rest",TransferApi.BASE));form.addView(text("CometBFT RPC",14,GOLD));form.addView(rpc);form.addView(text(tr(R.string.rest_label),14,GOLD));form.addView(rest);new AlertDialog.Builder(this).setTitle(tr(R.string.endpoints)).setView(form).setNegativeButton(tr(R.string.cancel),null).setPositiveButton(tr(R.string.save),(d,x)->{try{String r=RpcClient.endpoint(rpc.getText().toString()),s=RpcClient.endpoint(rest.getText().toString());prefs().edit().putString("rpc",r).putString("rest",s).apply();showWallet();}catch(Exception e){notice(tr(R.string.invalid_endpoints));}}).show();}
    private void refresh(){
        if(refreshing||balance==null||status==null||chatSelected||!foreground)return;
        refreshing=true;final long gen=viewGeneration;final TextView b=balance,t=status;final String a=address,rpc=prefs().getString("rpc",TransferApi.BASE),rest=prefs().getString("rest",TransferApi.BASE);
        t.setText(tr(R.string.checking));
        new Thread(()->{String val=null,msg=null;try{msg=RpcClient.status(rpc);val=RpcClient.balance(rest,a);}catch(Exception ignored){}
            final String v=val,m=msg;runOnUiThread(()->{refreshing=false;if(isDestroyed()||isFinishing()||gen!=viewGeneration||chatSelected||!foreground)return;
                if(v!=null){b.setText(v);t.setText(getString(R.string.updated,java.text.DateFormat.getTimeInstance(java.text.DateFormat.MEDIUM).format(new java.util.Date()),m));t.setTextColor(GOLD);}
                else{t.setText(tr(R.string.stale));t.setTextColor(0xfff0a070);}
            });},"wallet-rpc").start();
    }
    private void showChat(){chatSelected=true;if(appHeader!=null)appHeader.setVisibility(View.GONE);updateHistoryWarning();viewGeneration++;if(web!=null){attach(web);return;}if(starting)return;starting=true;attach(text(tr(R.string.chat_starting),19,GOLD));new Thread(()->{try{
        File root=new File(getNoBackupFilesDir(),"chat-v01");if(!root.exists()&&!root.mkdirs())throw new java.io.IOException("Cannot create chat storage");File ca=new File(root,"directory-ca.crt");try(InputStream in=getAssets().open("directory-ca.crt");FileOutputStream out=new FileOutputStream(ca)){byte[] buf=new byte[8192];int n;while((n=in.read(buf))!=-1)out.write(buf,0,n);}
        String historyKey;try{historyKey=ChatHistoryKey.load(root);}catch(Exception keyError){runOnUiThread(()->{starting=false;if(!isDestroyed()&&chatSelected)attach(text(tr(R.string.chat_history_key_error),18,GOLD));});return;}
        String html=Mobile.start(root.getAbsolutePath(),ca.getAbsolutePath(),vault.load(),historyKey);runOnUiThread(()->{starting=false;if(!isFinishing()&&!isDestroyed()){openPage(html);if(chatSelected)attach(web);updateHistoryWarning();}});
    }catch(Exception e){runOnUiThread(()->{starting=false;if(!isDestroyed()&&chatSelected)attach(text(tr(R.string.chat_failed),18,GOLD));});}},"aurum-chat").start();}
    private void openPage(String html){web=new WebView(this);web.setBackgroundColor(DARK);WebView.setWebContentsDebuggingEnabled(false);WebSettings s=web.getSettings();s.setJavaScriptEnabled(true);s.setAllowFileAccess(false);s.setAllowContentAccess(false);s.setBlockNetworkLoads(true);s.setJavaScriptCanOpenWindowsAutomatically(false);s.setSupportMultipleWindows(false);s.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);web.setWebViewClient(new WebViewClient(){@Override public boolean shouldOverrideUrlLoading(WebView v,WebResourceRequest r){return true;}@Override public boolean shouldOverrideUrlLoading(WebView v,String u){return true;}});web.setWebChromeClient(new WebChromeClient());web.addJavascriptInterface(new Bridge(),"AndroidBridge");web.loadDataWithBaseURL(ORIGIN,html,"text/html","UTF-8",null);}
    public static final class Bridge{@JavascriptInterface public String request(String method,String path,String token,String body){if(method==null||path==null||token==null||body==null)return "{\"status\":400,\"body\":\"Invalid request\"}";return Mobile.request(method,path,token,body);}}
    @Override protected void onDestroy(){foreground=false;clock.removeCallbacks(poll);if(web!=null){web.removeJavascriptInterface("AndroidBridge");if(web.getParent() instanceof ViewGroup)((ViewGroup)web.getParent()).removeView(web);web.destroy();web=null;}super.onDestroy();}
}
