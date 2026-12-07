package org.aurum.chat;

import java.net.URL;
import javax.net.ssl.HttpsURLConnection;
import java.io.InputStream;
import java.io.OutputStream;
import java.io.ByteArrayOutputStream;
import java.nio.charset.StandardCharsets;
import java.time.Instant;
import java.math.BigInteger;
import org.json.JSONObject;

/** Testnet 2 Public Alpha only. No user-configurable destination for spending. */
final class TransferApi {
    static final String BASE="https://144.24.241.73:18118";
    static final String NODE="f234bbffe4b3eeb6b5d4b97d974877301357b82b";
    static final String TX="/cosmos/tx/v1beta1/txs";
    static final BigInteger FEE=BigInteger.valueOf(10000);
    static final BigInteger CAP=new BigInteger("100000000000000");
    static final class Missing extends Exception {}
    static final class ReadBusy extends Exception {}
    static final class Account {
        final String number,sequence;
        Account(String n,String s){number=n;sequence=s;}
    }
    static JSONObject request(String path,JSONObject body,boolean allow404)throws Exception {
        HttpsURLConnection c=(HttpsURLConnection)new URL(BASE+path).openConnection();
        c.setConnectTimeout(8000);c.setReadTimeout(12000);c.setInstanceFollowRedirects(false);c.setUseCaches(false);
        c.setRequestProperty("Accept","application/json");
        try {
            if(body!=null){byte[] bytes=body.toString().getBytes(StandardCharsets.UTF_8);c.setRequestMethod("POST");c.setDoOutput(true);c.setRequestProperty("Content-Type","application/json");c.setFixedLengthStreamingMode(bytes.length);try(OutputStream out=c.getOutputStream()){out.write(bytes);}}
            int code=c.getResponseCode();
            if(code==429 && body==null &&
               path.startsWith("/aurum/v1/staking/"))
                throw new ReadBusy();if(code==404&&allow404)throw new Missing();if(code!=200)throw new IllegalStateException("HTTP "+code);
            try(InputStream in=c.getInputStream();ByteArrayOutputStream out=new ByteArrayOutputStream()){
                byte[] buf=new byte[4096];int n;while((n=in.read(buf))!=-1){if(out.size()+n>262144)throw new IllegalStateException("Response limit");out.write(buf,0,n);}return new JSONObject(new String(out.toByteArray(),StandardCharsets.UTF_8));
            }
        } finally {c.disconnect();}
    }

    static JSONObject stakingSnapshot(String wallet)throws Exception {

        if(!address(wallet))
            throw new IllegalArgumentException();

        for(int attempt=0;attempt<3;attempt++){

            try {
                return request(
                    "/aurum/v1/staking/"+wallet,
                    null,false
                );

            } catch(ReadBusy busy) {

                if(attempt==2)throw busy;

                Thread.sleep(5500);
            }
        }

        throw new IllegalStateException();
    }

    static String uint(String s)throws Exception {if(!s.matches("0|[1-9][0-9]{0,19}")||new BigInteger(s).bitLength()>64)throw new IllegalArgumentException("Invalid uint");return s;}
    static boolean address(String a){
        if(a==null||!a.matches("aur1[qpzry9x8gf2tvdw0s3jn54khce6mua7l]{38}"))return false;
        final String alphabet="qpzry9x8gf2tvdw0s3jn54khce6mua7l";int chk=1;
        for(char x:"aur".toCharArray())chk=step(chk,x>>5);chk=step(chk,0);for(char x:"aur".toCharArray())chk=step(chk,x&31);
        for(int i=4;i<a.length();i++)chk=step(chk,alphabet.indexOf(a.charAt(i)));return chk==1;
    }
    static boolean validator(String a){
        String hrp="aurvaloper",alphabet="qpzry9x8gf2tvdw0s3jn54khce6mua7l";
        if(a==null||!a.matches("aurvaloper1[qpzry9x8gf2tvdw0s3jn54khce6mua7l]{38}"))return false;
        int chk=1;for(char x:hrp.toCharArray())chk=step(chk,x>>5);chk=step(chk,0);for(char x:hrp.toCharArray())chk=step(chk,x&31);
        for(int i=hrp.length()+1;i<a.length();i++)chk=step(chk,alphabet.indexOf(a.charAt(i)));return chk==1;
    }
    private static int step(int chk,int x){int top=chk>>>25;chk=((chk&0x1ffffff)<<5)^x;int[] g={0x3b6a57b2,0x26508e6d,0x1ea119fa,0x3d4233dd,0x2a1462b3};for(int i=0;i<5;i++)if(((top>>>i)&1)!=0)chk^=g[i];return chk;}
    static String height()throws Exception {
        JSONObject r=request("/status",null,false).getJSONObject("result"),n=r.getJSONObject("node_info"),s=r.getJSONObject("sync_info");
        if(!RpcClient.CHAIN.equals(n.getString("network"))||!NODE.equals(n.getString("id"))||s.getBoolean("catching_up")||!"0".equals(r.getJSONObject("validator_info").getString("voting_power")))throw new IllegalStateException("Wrong node or syncing");
        long age=Instant.now().getEpochSecond()-Instant.parse(s.getString("latest_block_time")).getEpochSecond();if(age>60||age< -30)throw new IllegalStateException("Stale chain");
        String h=uint(s.getString("latest_block_height"));if(h.equals("0"))throw new IllegalStateException("No blocks");return h;
    }
    static Account account(String address)throws Exception {
        if(!address(address))throw new IllegalArgumentException();JSONObject a=request("/cosmos/auth/v1beta1/accounts/"+address,null,false).getJSONObject("account");
        if(!"/cosmos.auth.v1beta1.BaseAccount".equals(a.getString("@type"))||!address.equals(a.getString("address")))throw new IllegalStateException("Wrong account");
        return new Account(uint(a.getString("account_number")),uint(a.getString("sequence")));
    }
    static BigInteger balance(String address)throws Exception {
        if(!address(address))throw new IllegalArgumentException();JSONObject b=request("/cosmos/bank/v1beta1/balances/"+address+"/by_denom?denom=uaur",null,false).getJSONObject("balance");
        if(!"uaur".equals(b.getString("denom")))throw new IllegalStateException("Wrong denomination");return new BigInteger(uint(b.getString("amount")));
    }
    static JSONObject broadcast(String raw)throws Exception {return request(TX,new JSONObject().put("tx_bytes",raw).put("mode","BROADCAST_MODE_SYNC"),false).getJSONObject("tx_response");}
    static JSONObject confirmed(String hash)throws Exception {
        if(!hash.matches("[0-9A-F]{64}"))throw new IllegalArgumentException();JSONObject t=request(TX+"/"+hash,null,true).getJSONObject("tx_response");
        if(!hash.equalsIgnoreCase(t.getString("txhash"))||new BigInteger(uint(t.getString("height"))).signum()<=0)throw new IllegalStateException("Not confirmed");return t;
    }
}
