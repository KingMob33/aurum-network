package org.aurum.chat;

import android.app.Activity;
import android.content.Context;
import android.content.res.Configuration;
import android.os.Bundle;
import android.os.Build;
import android.view.WindowManager;
import android.widget.*;
import java.math.BigDecimal;
import java.math.BigInteger;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.HashSet;
import java.util.Locale;
import org.json.JSONObject;
import org.json.JSONArray;

public final class StakingActivity extends Activity {
    private static final int GOLD=0xffd4b56a,DARK=0xff101012,PANEL=0xff1b1b20,GREEN=0xff8bdca1,GRAY=0xffdddddd;
    private LinearLayout rows,actions; private TextView status; private Button refresh; private boolean visited;
    private String address; private boolean loading;
    private static void need(boolean ok){if(!ok)throw new IllegalArgumentException();}
    @Override protected void attachBaseContext(Context base){String lang=base.getSharedPreferences("appearance",MODE_PRIVATE).getString("language","en");if(!lang.equals("it")&&!lang.equals("es"))lang="en";Configuration c=new Configuration(base.getResources().getConfiguration());c.setLocale(Locale.forLanguageTag(lang));super.attachBaseContext(base.createConfigurationContext(c));}
    private int dp(int n){return (int)(n*getResources().getDisplayMetrics().density+.5f);}
    private TextView text(String s,int size,int color){TextView t=new TextView(this);t.setText(s);t.setTextSize(size);t.setTextColor(color);t.setPadding(0,dp(4),0,dp(4));return t;}
    private Button button(int id,Runnable r){Button b=new Button(this);b.setText(id);b.setAllCaps(false);b.setMinimumHeight(dp(48));b.setTextColor(GOLD);b.setOnClickListener(v->r.run());return b;}
    @Override protected void onCreate(Bundle state){super.onCreate(state);getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        address=getIntent().getStringExtra("address");if(!TransferApi.address(address)){finish();return;}
        LinearLayout root=new LinearLayout(this);root.setOrientation(LinearLayout.VERTICAL);root.setPadding(dp(16),dp(8),dp(16),dp(12));root.setBackgroundColor(DARK);
        root.setOnApplyWindowInsetsListener((v,insets)->{if(Build.VERSION.SDK_INT>=30){android.graphics.Insets i=insets.getInsets(android.view.WindowInsets.Type.systemBars()|android.view.WindowInsets.Type.displayCutout());v.setPadding(i.left+dp(16),i.top+dp(8),i.right+dp(16),i.bottom+dp(12));}return insets;});
        root.addView(text(getString(R.string.stake_title),25,GOLD));root.addView(text(address,13,GRAY));root.addView(button(R.string.back_wallet,()->finish()));refresh=button(R.string.stake_refresh,()->load());root.addView(refresh);actions=new LinearLayout(this);actions.setOrientation(LinearLayout.VERTICAL);root.addView(actions);status=text("",14,GOLD);root.addView(status);
        ScrollView scroll=new ScrollView(this);rows=new LinearLayout(this);rows.setOrientation(LinearLayout.VERTICAL);scroll.addView(rows);root.addView(scroll,new LinearLayout.LayoutParams(-1,0,1));setContentView(root);load();
    }
    private static final class Item {final String label,value,detail;final int color;Item(String a,String b,String c,int d){label=a;value=b;detail=c;color=d;}}
    private void add(Item t){LinearLayout card=new LinearLayout(this);card.setOrientation(LinearLayout.VERTICAL);card.setBackgroundColor(PANEL);card.setPadding(dp(10),dp(6),dp(10),dp(6));LinearLayout.LayoutParams p=new LinearLayout.LayoutParams(-1,-2);p.bottomMargin=dp(8);rows.addView(card,p);card.addView(text(t.label,15,GRAY));if(!t.value.isEmpty())card.addView(text(t.value,19,t.color));if(!t.detail.isEmpty()){TextView d=text(t.detail,13,GRAY);d.setTextIsSelectable(true);card.addView(d);}}
    private static JSONArray array(JSONObject o,String k,int max)throws Exception{JSONArray a=o.getJSONArray(k);need(a.length()<=max);return a;}
    private static String val(String s){need(TransferApi.validator(s));return s;}
    @Override protected void onResume(){super.onResume();if(visited&&rows!=null){visited=false;load();}}
    private void addActions(HashMap<String,String> names,ArrayList<String> active,ArrayList<String> owned,ArrayList<String> claimable){
        if(!getSharedPreferences("transfer-pending-v03",MODE_PRIVATE).getString("hash","").isEmpty()){actions.addView(text(getString(R.string.send_pending),14,GOLD));actions.addView(button(R.string.send_check,()->{visited=true;startActivity(new android.content.Intent(this,SendActivity.class));}));return;}
        LinearLayout line=new LinearLayout(this),line2=new LinearLayout(this);
        Button d=button(R.string.stake_delegate,()->choose(names,active,R.string.stake_source,v->open("delegate",v,"")));d.setEnabled(!active.isEmpty());line.addView(d,new LinearLayout.LayoutParams(0,-2,1));
        Button u=button(R.string.stake_undelegate,()->choose(names,owned,R.string.stake_source,v->open("undelegate",v,"")));u.setEnabled(!owned.isEmpty());line.addView(u,new LinearLayout.LayoutParams(0,-2,1));
        Button r=button(R.string.stake_redelegate,()->choose(names,owned,R.string.stake_source,v->{ArrayList<String> dst=new ArrayList<>(active);dst.remove(v);choose(names,dst,R.string.stake_destination,w->open("redelegate",v,w));}));r.setEnabled(!owned.isEmpty()&&!active.isEmpty());line2.addView(r,new LinearLayout.LayoutParams(0,-2,1));
        Button c=button(R.string.stake_claim,()->choose(names,claimable,R.string.stake_source,v->open("claim",v,"")));c.setEnabled(!claimable.isEmpty());line2.addView(c,new LinearLayout.LayoutParams(0,-2,1));actions.addView(line);actions.addView(line2);
    }
    private void choose(HashMap<String,String> names,ArrayList<String> values,int title,java.util.function.Consumer<String> done){if(values.isEmpty()){Toast.makeText(this,R.string.stake_no_selection,Toast.LENGTH_SHORT).show();return;}String[] items=new String[values.size()];for(int i=0;i<items.length;i++){String a=values.get(i);items[i]=names.get(a)+"\n"+a;}new android.app.AlertDialog.Builder(this).setTitle(title).setItems(items,(d,w)->done.accept(values.get(w))).setNegativeButton(R.string.cancel,null).show();}
    private void open(String op,String src,String dst){visited=true;startActivity(new android.content.Intent(this,SendActivity.class).putExtra("stake_mode",op).putExtra("stake_src",src).putExtra("stake_dst",dst).putExtra("stake_wallet",address));}
    private void load(){if(loading)return;loading=true;refresh.setEnabled(false);rows.removeAllViews();actions.removeAllViews();status.setText(R.string.stake_loading);
        new Thread(()->{try{
            String before=TransferApi.height();JSONObject o=TransferApi.stakingSnapshot(address);need(address.equals(o.getString("address"))&&RpcClient.CHAIN.equals(o.getString("chain")));String h=TransferApi.uint(o.getString("height"));need(new BigInteger(h).compareTo(new BigInteger(before))>=0);
            String payout=o.getString("withdraw_address");
            need(TransferApi.address(payout));
            BigDecimal delegated=StakeAmounts.uint(o.getString("delegated_total")),reward=StakeAmounts.decimal(o.getString("reward_total")),unbond=StakeAmounts.uint(o.getString("unbonding_total"));BigDecimal seconds=StakeAmounts.uint(o.getString("unbonding_seconds"));need(seconds.signum()>0);String days=seconds.divide(BigDecimal.valueOf(86400),4,java.math.RoundingMode.UP).stripTrailingZeros().toPlainString();
            ArrayList<Item> list=new ArrayList<>();list.add(new Item(getString(R.string.stake_readonly),"","",GOLD));list.add(new Item(getString(R.string.stake_delegated),StakeAmounts.aur(delegated),"",GOLD));list.add(new Item(getString(R.string.stake_rewards),StakeAmounts.aur(reward),"",GREEN));list.add(new Item(getString(R.string.stake_unbonding),StakeAmounts.aur(unbond),getString(R.string.stake_period,days),GOLD));
            HashMap<String,String> names=new java.util.LinkedHashMap<>();ArrayList<String> active=new ArrayList<>(),owned=new ArrayList<>(),claimable=new ArrayList<>();ArrayList<Item> validators=new ArrayList<>();JSONArray vs=array(o,"validators",100);need(vs.length()>0);
            for(int i=0;i<vs.length();i++){JSONObject v=vs.getJSONObject(i);String a=val(v.getString("address")),name=v.getString("moniker");need(name.length()<=256&&!names.containsKey(a));if(name.isEmpty())name=a;names.put(a,name);String st=v.getString("status");int id;if(st.equals("BOND_STATUS_BONDED"))id=R.string.stake_bonded;else if(st.equals("BOND_STATUS_UNBONDING"))id=R.string.stake_unbonding_status;else if(st.equals("BOND_STATUS_UNBONDED"))id=R.string.stake_unbonded;else throw new IllegalArgumentException();boolean jailed=v.getBoolean("jailed");if(!jailed&&st.equals("BOND_STATUS_BONDED"))active.add(a);validators.add(new Item(name,getString(R.string.stake_validator_stake)+": "+StakeAmounts.aur(StakeAmounts.uint(v.getString("tokens"))),getString(id)+(jailed?" · "+getString(R.string.stake_jailed):"")+" · "+getString(R.string.stake_commission,StakeAmounts.percent(v.getString("commission")))+"\n"+a,jailed?0xfff0a070:GOLD));}
            list.add(new Item(getString(R.string.stake_your_delegations),"","",GOLD));JSONArray ds=array(o,"delegations",100);BigDecimal sum=BigDecimal.ZERO;HashSet<String> seen=new HashSet<>();for(int i=0;i<ds.length();i++){JSONObject d=ds.getJSONObject(i);String a=val(d.getString("validator"));need(names.containsKey(a)&&seen.add(a));BigDecimal n=StakeAmounts.uint(d.getString("amount"));sum=sum.add(n);if(n.signum()>0)owned.add(a);list.add(new Item(names.get(a),StakeAmounts.aur(n),a,GOLD));}StakeAmounts.equal(sum,delegated);if(ds.length()==0)list.add(new Item(getString(R.string.stake_no_delegations),"","",GOLD));
            list.add(new Item(getString(R.string.stake_by_validator),"","",GOLD));JSONArray rs=array(o,"rewards",100);sum=BigDecimal.ZERO;HashSet<String> rewarded=new HashSet<>();for(int i=0;i<rs.length();i++){JSONObject r=rs.getJSONObject(i);String a=val(r.getString("validator"));need(seen.contains(a)&&rewarded.add(a));BigDecimal n=StakeAmounts.decimal(r.getString("amount"));sum=sum.add(n);if(address.equals(payout)&&
                    n.compareTo(BigDecimal.ONE)>=0&&
                    owned.contains(a))claimable.add(a);list.add(new Item(names.get(a),StakeAmounts.aur(n),a,GREEN));}StakeAmounts.equal(sum,reward);if(rs.length()==0)list.add(new Item(getString(R.string.stake_no_rewards),"","",GOLD));
            list.add(new Item(getString(R.string.stake_entries),"","",GOLD));JSONArray us=array(o,"unbonding",700);sum=BigDecimal.ZERO;for(int i=0;i<us.length();i++){JSONObject u=us.getJSONObject(i);String a=val(u.getString("validator"));BigDecimal n=StakeAmounts.uint(u.getString("amount"));sum=sum.add(n);String when=java.text.DateFormat.getDateTimeInstance().format(java.util.Date.from(java.time.Instant.parse(u.getString("completion_time"))));list.add(new Item(names.containsKey(a)?names.get(a):a,StakeAmounts.aur(n),getString(R.string.stake_completion,when)+"\n"+a,GOLD));}StakeAmounts.equal(sum,unbond);if(us.length()==0)list.add(new Item(getString(R.string.stake_no_entries),"","",GOLD));
            list.add(new Item(getString(R.string.stake_validators),"","",GOLD));list.addAll(validators);
            if(!address.equals(payout)){
                list.add(new Item(
                    getString(R.string.stake_claim_external),
                    "",payout,0xfff0a070
                ));
            }
            runOnUiThread(()->{if(isDestroyed()||isFinishing())return;loading=false;refresh.setEnabled(true);status.setText(getString(R.string.history_snapshot,h));for(Item t:list)add(t);addActions(names,active,owned,claimable);});
        }catch(Exception e){runOnUiThread(()->{if(isDestroyed()||isFinishing())return;loading=false;refresh.setEnabled(true);status.setText(R.string.stake_error);});}},"aurum-staking-read").start();
    }
}
