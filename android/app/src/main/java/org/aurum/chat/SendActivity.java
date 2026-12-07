package org.aurum.chat;

import android.app.Activity;
import android.app.AlertDialog;
import android.app.KeyguardManager;
import android.content.Context;
import android.content.Intent;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.SharedPreferences;
import android.content.res.Configuration;
import android.hardware.biometrics.BiometricPrompt;
import android.os.Build;
import android.os.Bundle;
import android.os.CancellationSignal;
import android.graphics.Color;
import android.text.InputType;
import android.view.WindowManager;
import android.widget.*;
import java.math.BigDecimal;
import java.math.BigInteger;
import java.util.Locale;
import java.util.concurrent.atomic.AtomicBoolean;
import org.json.JSONObject;
import mobile.Mobile;

public final class SendActivity extends Activity {
    private static final int GOLD=0xffd4b56a,DARK=0xff101012;
    private static final int AUTH=61;
    private static final AtomicBoolean BUSY=new AtomicBoolean(false);
    private EditText recipient,amount;private TextView result;private Button send,check,copy,back;
    private WalletVault vault;private String from="",toAuth,amountAuth;
    private boolean authenticating;private CancellationSignal cancellation;
    private String lastHash="";
    private volatile boolean completed;
    private String op="send",source="",destination="";
    private boolean staking(){return !op.equals("send");}
    private boolean claim(){return op.equals("claim");}
    private int opLabel(){switch(op){case "delegate":return R.string.stake_delegate;case "undelegate":return R.string.stake_undelegate;case "redelegate":return R.string.stake_redelegate;case "claim":return R.string.stake_claim;default:return R.string.send_title;}}
    @Override protected void attachBaseContext(Context base){String lang=base.getSharedPreferences("appearance",MODE_PRIVATE).getString("language","en");if(!lang.equals("it")&&!lang.equals("es"))lang="en";Configuration cfg=new Configuration(base.getResources().getConfiguration());cfg.setLocale(Locale.forLanguageTag(lang));super.attachBaseContext(base.createConfigurationContext(cfg));}
    private int dp(int n){return (int)(n*getResources().getDisplayMetrics().density+.5f);}
    private TextView text(String s,int size){TextView t=new TextView(this);t.setText(s);t.setTextSize(size);t.setTextColor(GOLD);t.setPadding(0,dp(5),0,dp(5));return t;}
    private Button button(int id,Runnable r){Button b=new Button(this);b.setText(id);b.setAllCaps(false);b.setMinimumHeight(dp(48));b.setTextColor(GOLD);b.setOnClickListener(v->r.run());return b;}
    private boolean alive(){return !isFinishing()&&!isDestroyed();}
    private SharedPreferences journal(){return getSharedPreferences("transfer-pending-v03",MODE_PRIVATE);}
    private String pending(){return journal().getString("hash","");}
    private void updateButtons(){boolean busy=BUSY.get()||authenticating;send.setEnabled(!busy&&!completed&&pending().isEmpty()&&!from.isEmpty());recipient.setEnabled(!staking()&&!busy&&!completed);amount.setEnabled(!claim()&&!busy&&!completed);back.setEnabled(!busy);back.setText(staking()?(completed?R.string.stake_done:R.string.stake_back):(completed?R.string.send_done:R.string.back_wallet));check.setEnabled(!busy&&!pending().isEmpty());copy.setEnabled(!lastHash.isEmpty()||!pending().isEmpty());}
    @Override protected void onCreate(Bundle state){super.onCreate(state);getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);vault=new WalletVault(getNoBackupFilesDir());
        LinearLayout root=new LinearLayout(this);root.setOrientation(LinearLayout.VERTICAL);root.setPadding(dp(18),dp(12),dp(18),dp(20));root.setBackgroundColor(DARK);
        ScrollView sc=new ScrollView(this);sc.addView(root);sc.setBackgroundColor(DARK);sc.setOnApplyWindowInsetsListener((v,insets)->{if(Build.VERSION.SDK_INT>=30){android.graphics.Insets i=insets.getInsets(android.view.WindowInsets.Type.systemBars()|android.view.WindowInsets.Type.displayCutout()|android.view.WindowInsets.Type.ime());v.setPadding(i.left,i.top,i.right,i.bottom);}return insets;});setContentView(sc);
        String requested=getIntent().getStringExtra("stake_mode");
        if(requested!=null){op=requested;source=getIntent().getStringExtra("stake_src");destination=getIntent().getStringExtra("stake_dst");if(destination==null)destination="";
            if(!(op.equals("delegate")||op.equals("undelegate")||op.equals("redelegate")||op.equals("claim"))||!TransferApi.validator(source)||(op.equals("redelegate")?(!TransferApi.validator(destination)||source.equals(destination)):!destination.isEmpty())){finish();return;}}
        root.addView(text(getString(opLabel()),26));root.addView(text(getString(staking()?R.string.stake_write_warning:R.string.send_warning),14));
        try{from=Mobile.walletAddress(vault.load());if(!TransferApi.address(from))from="";}catch(Exception ignored){}
        if(staking()&&!from.equals(getIntent().getStringExtra("stake_wallet"))){finish();return;}
        root.addView(text(getString(R.string.send_from)+"\n"+from,14));root.addView(text(getString(staking()?R.string.stake_source:R.string.send_to),16));
        recipient=new EditText(this);recipient.setSingleLine(true);recipient.setInputType(InputType.TYPE_CLASS_TEXT|InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);recipient.setHint("aur1…");recipient.setImportantForAutofill(android.view.View.IMPORTANT_FOR_AUTOFILL_NO);root.addView(recipient);if(staking()){recipient.setText(source);recipient.setSingleLine(false);recipient.setFocusable(false);if(op.equals("redelegate"))root.addView(text(getString(R.string.stake_destination)+"\n"+destination,15));}
        if(!claim())root.addView(text(getString(R.string.send_amount),16));amount=new EditText(this);amount.setSingleLine(true);amount.setInputType(InputType.TYPE_CLASS_NUMBER|InputType.TYPE_NUMBER_FLAG_DECIMAL);amount.setHint("0.01");root.addView(amount);if(claim())amount.setVisibility(android.view.View.GONE);
        root.addView(text(getString(staking()?R.string.stake_fee:R.string.send_fee),15));send=button(staking()?R.string.stake_review:R.string.send_review,()->review());root.addView(send);check=button(R.string.send_check,()->checkPending());root.addView(check);copy=button(R.string.send_copy,()->{String h=pending();if(h.isEmpty())h=lastHash;if(!h.isEmpty())((ClipboardManager)getSystemService(CLIPBOARD_SERVICE)).setPrimaryClip(ClipData.newPlainText("AURUM TXID",h));});root.addView(copy);
        result=text("",15);result.setTextIsSelectable(true);root.addView(result);back=button(R.string.back_wallet,()->finish());root.addView(back);if(!pending().isEmpty())result.setText(getString(R.string.send_pending)+"\n"+pending());else if(from.isEmpty())result.setText(R.string.unavailable);updateButtons();
    }
    @Override protected void onResume(){super.onResume();if(send!=null){updateButtons();if(!pending().isEmpty()&&!BUSY.get())result.setText(getString(R.string.send_pending)+"\n"+pending());}}
    private void review(){if(completed||BUSY.get()||authenticating||!pending().isEmpty())return;
        if(staking()) {reviewStake();return;}
        String to=recipient.getText().toString().trim(),s=amount.getText().toString().trim().replace(',','.');
        if(!TransferApi.address(to)||to.equals(from)||!s.matches("[0-9]{1,7}(\\.[0-9]{1,8})?")){result.setText(R.string.send_invalid);return;}
        try{BigInteger u=new BigDecimal(s).movePointRight(8).toBigIntegerExact();if(u.signum()<=0||u.compareTo(TransferApi.CAP)>0)throw new IllegalArgumentException();String a=u.toString();String display=new BigDecimal(u,8).toPlainString();String total=new BigDecimal(u.add(TransferApi.FEE),8).toPlainString();
            new AlertDialog.Builder(this).setTitle(R.string.send_review).setMessage(getString(R.string.send_confirm,to,display,total)).setNegativeButton(R.string.cancel,null).setPositiveButton(R.string.send_authorize,(d,w)->authorize(to,a)).show();
        }catch(Exception e){result.setText(R.string.send_invalid);}
    }
    private void reviewStake(){
        try {String a="0",display="";if(!claim()){
            String s=amount.getText().toString().trim().replace(',','.');if(!s.matches("[0-9]{1,7}(\\.[0-9]{1,8})?"))throw new IllegalArgumentException();
            BigInteger u=new BigDecimal(s).movePointRight(8).toBigIntegerExact();if(u.signum()<=0||u.compareTo(TransferApi.CAP)>0)throw new IllegalArgumentException();a=u.toString();display=getString(R.string.send_amount)+": "+new BigDecimal(u,8).toPlainString()+" AUR\n";
        }
        String msg=getString(opLabel())+"\n"+getString(R.string.stake_source)+": "+source+"\n"+(destination.isEmpty()?"":getString(R.string.stake_destination)+": "+destination+"\n")+display+getString(R.string.stake_fee)+"\n"+getString(op.equals("undelegate")?R.string.stake_undelegate_warning:op.equals("redelegate")?R.string.stake_redelegate_warning:claim()?R.string.stake_claim_warning:R.string.stake_delegate_warning);
        final String u=a;new AlertDialog.Builder(this).setTitle(R.string.stake_review).setMessage(msg).setNegativeButton(R.string.cancel,null).setPositiveButton(R.string.stake_authorize,(d,w)->authorize(source,u)).show();
        }catch(Exception e){result.setText(R.string.stake_invalid);}
    }
    private void authorize(String to,String a){if(authenticating||BUSY.get()||!pending().isEmpty())return;KeyguardManager km=(KeyguardManager)getSystemService(KEYGUARD_SERVICE);if(km==null||!km.isDeviceSecure()){result.setText(R.string.send_lock);return;}
        toAuth=to;amountAuth=a;authenticating=true;updateButtons();
        try{if(Build.VERSION.SDK_INT>=30){cancellation=new CancellationSignal();new BiometricPrompt.Builder(this).setTitle(getString(staking()?R.string.stake_authorize:R.string.send_authorize)).setAllowedAuthenticators(android.hardware.biometrics.BiometricManager.Authenticators.BIOMETRIC_STRONG|android.hardware.biometrics.BiometricManager.Authenticators.DEVICE_CREDENTIAL).build().authenticate(cancellation,getMainExecutor(),new BiometricPrompt.AuthenticationCallback(){@Override public void onAuthenticationSucceeded(BiometricPrompt.AuthenticationResult r){authDone(true);}@Override public void onAuthenticationError(int code,CharSequence msg){authDone(false);}});}else{Intent i=km.createConfirmDeviceCredentialIntent(getString(staking()?R.string.stake_authorize:R.string.send_authorize),getString(R.string.send_warning));if(i==null){authDone(false);return;}startActivityForResult(i,AUTH);}}catch(Exception ex){authDone(false);}
    }
    @Override protected void onActivityResult(int request,int code,Intent data){super.onActivityResult(request,code,data);if(request==AUTH)authDone(code==RESULT_OK);}
    private void authDone(boolean ok){if(!authenticating)return;authenticating=false;String t=toAuth,a=amountAuth;toAuth=null;amountAuth=null;if(!alive())return;updateButtons();if(ok&&t!=null&&a!=null)submit(t,a);else result.setText(R.string.send_cancelled);}
    private void showResult(String message){runOnUiThread(()->{if(alive()){result.setText(message);updateButtons();}});}
    private void submit(String to,String a){if(!BUSY.compareAndSet(false,true))return;updateButtons();result.setText(R.string.send_working);
        new Thread(()->{String msg;try{
            if(!pending().isEmpty())throw new IllegalStateException("Pending");
            TransferApi.height();
            if(staking())preflightStake(a);
            TransferApi.Account account=TransferApi.account(from);BigInteger required=TransferApi.FEE.add(!staking()||op.equals("delegate")?new BigInteger(a):BigInteger.ZERO);
            if(TransferApi.balance(from).compareTo(required)<0){msg=getString(R.string.send_insufficient);returnResult(msg);return;}
            String h=TransferApi.height();JSONObject signed=new JSONObject(staking()?Mobile.signStake(vault.load(),op,from,source,destination,a,account.number,account.sequence,h):Mobile.signTransfer(vault.load(),from,to,a,account.number,account.sequence,h));
            String hash=signed.getString("txhash"),timeout=TransferApi.uint(signed.getString("timeout_height"));if(!hash.matches("[0-9A-F]{64}")||!new BigInteger(h).add(BigInteger.valueOf(30)).toString().equals(timeout))throw new IllegalStateException("Signer output");
            if(!journal().edit().putString("hash",hash).putString("from",from).putString("account",account.number).putString("seq",account.sequence).putString("timeout",timeout).commit())throw new IllegalStateException("Pending storage failed");
            JSONObject r=TransferApi.broadcast(signed.getString("tx_bytes"));if(!hash.equalsIgnoreCase(r.getString("txhash")))throw new IllegalStateException("TXID mismatch");
            if(r.getInt("code")!=0)msg=getString(R.string.send_rejected,r.getInt("code"))+"\n"+hash;
            else {msg=getString(R.string.send_accepted)+"\n"+hash;for(int i=0;i<4;i++){Thread.sleep(2500);try{msg=resolve(hash);break;}catch(TransferApi.Missing ignored){}}}
        }catch(Exception e){String h=pending();msg=h.isEmpty()?getString(R.string.send_preflight):getString(R.string.send_unknown)+"\n"+h;}
        returnResult(msg);},"aurum-native-transfer").start();
    }
    private void preflightStake(String a)throws Exception {
        JSONObject o=TransferApi.stakingSnapshot(from);
        if(!from.equals(o.getString("address"))||!RpcClient.CHAIN.equals(o.getString("chain")))throw new IllegalStateException();
        BigInteger snapshot=new BigInteger(TransferApi.uint(o.getString("height"))),head=new BigInteger(TransferApi.height());
        if(snapshot.signum()<=0||snapshot.compareTo(head)>0||head.subtract(snapshot).compareTo(BigInteger.valueOf(10))>0)throw new IllegalStateException();
        org.json.JSONArray vs=o.getJSONArray("validators"),ds=o.getJSONArray("delegations"),rs=o.getJSONArray("rewards");if(vs.length()>100||ds.length()>100||rs.length()>100)throw new IllegalStateException();
        String target=op.equals("delegate")?source:destination;
        if(!target.isEmpty()){boolean found=false;for(int i=0;i<vs.length();i++){JSONObject v=vs.getJSONObject(i);if(target.equals(v.getString("address")))found=!v.getBoolean("jailed")&&"BOND_STATUS_BONDED".equals(v.getString("status"));}if(!found)throw new IllegalStateException();}
        if(!op.equals("delegate")){BigInteger available=BigInteger.ZERO;for(int i=0;i<ds.length();i++){JSONObject d=ds.getJSONObject(i);if(source.equals(d.getString("validator")))available=new BigInteger(TransferApi.uint(d.getString("amount")));}if(available.signum()<=0||(!claim()&&available.compareTo(new BigInteger(a))<0))throw new IllegalStateException();}
        if(claim()){
            if(!from.equals(o.getString("withdraw_address")))
                throw new IllegalStateException("Unexpected payout address");
            boolean ok=false;for(int i=0;i<rs.length();i++){JSONObject r=rs.getJSONObject(i);if(source.equals(r.getString("validator")))ok=StakeAmounts.decimal(r.getString("amount")).compareTo(BigDecimal.ONE)>=0;}if(!ok)throw new IllegalStateException();}
    }
    private void returnResult(String msg){BUSY.set(false);showResult(msg);}
    private String resolve(String hash)throws Exception {JSONObject r=TransferApi.confirmed(hash);int code=r.getInt("code");String h=r.getString("height");if(!journal().edit().clear().commit())throw new IllegalStateException("Storage error");lastHash=hash;completed=code==0;return getString(code==0?R.string.send_confirmed:R.string.send_failed_onchain,h,code)+"\n"+hash;}
    private void checkPending(){if(!BUSY.compareAndSet(false,true))return;updateButtons();result.setText(R.string.send_working);new Thread(()->{String msg;String hash=pending();try{
            if(hash.isEmpty())throw new IllegalStateException();try{msg=resolve(hash);}catch(TransferApi.Missing missing){msg=getString(R.string.send_unknown)+"\n"+hash;
                // A Caddy 404 is indistinguishable from a missing transaction; never clear on 404 alone.
                String h=TransferApi.height(),t=journal().getString("timeout","");String sender=journal().getString("from","");
                if(new BigInteger(h).compareTo(new BigInteger(TransferApi.uint(t)))>0&&sender.equals(from)){
                    TransferApi.Account account=TransferApi.account(sender);
                    if(account.number.equals(journal().getString("account",""))&&account.sequence.equals(journal().getString("seq",""))){
                        if(!journal().edit().clear().commit())throw new IllegalStateException("Storage error");lastHash=hash;msg=getString(R.string.send_expired)+"\n"+hash;
                    }
                }
            }
        }catch(Exception e){msg=getString(R.string.send_unknown)+"\n"+hash;}returnResult(msg);},"aurum-native-check").start();}
    @Override protected void onDestroy(){authenticating=false;toAuth=null;amountAuth=null;if(cancellation!=null)cancellation.cancel();super.onDestroy();}
}
