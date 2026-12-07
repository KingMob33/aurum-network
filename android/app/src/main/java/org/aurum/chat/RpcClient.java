package org.aurum.chat;
import java.net.URL;
import java.net.URI;
import javax.net.ssl.HttpsURLConnection;
import java.io.InputStream;
import java.io.ByteArrayOutputStream;
import java.nio.charset.StandardCharsets;
import java.math.BigInteger;
import java.math.BigDecimal;
import java.time.Instant;
import org.json.JSONObject;
import org.json.JSONArray;

final class RpcClient {
    static final String CHAIN="aurum-testnet-2";
    static String endpoint(String input)throws Exception{
        String s=input.trim().replaceAll("/+$","");if(s.isEmpty())s=TransferApi.BASE;
        URI u=new URI(s);if(!"https".equalsIgnoreCase(u.getScheme())||u.getHost()==null||u.getUserInfo()!=null||u.getQuery()!=null||u.getFragment()!=null)throw new IllegalArgumentException("Use a valid HTTPS base URL");if(!TransferApi.BASE.equals(s))throw new IllegalArgumentException("Use the Testnet 2 endpoint");return s;
    }
    static JSONObject get(String base,String path)throws Exception{
        if(base.isEmpty())throw new IllegalStateException("HTTPS endpoint not configured");
        HttpsURLConnection c=(HttpsURLConnection)new URL(endpoint(base)+path).openConnection();
        c.setConnectTimeout(8000);c.setReadTimeout(12000);c.setInstanceFollowRedirects(false);c.setUseCaches(false);c.setRequestProperty("Accept","application/json");
        try{if(c.getResponseCode()!=200)throw new IllegalStateException("HTTP "+c.getResponseCode());
            try(InputStream in=c.getInputStream();ByteArrayOutputStream out=new ByteArrayOutputStream()){
                byte[] buf=new byte[8192];int n;while((n=in.read(buf))!=-1){if(out.size()+n>2000000)throw new IllegalStateException("Response too large");out.write(buf,0,n);}return new JSONObject(new String(out.toByteArray(),StandardCharsets.UTF_8));
            }
        }finally{c.disconnect();}
    }
    static String status(String rpc)throws Exception{
        JSONObject r=get(rpc,"/status").getJSONObject("result"),node=r.getJSONObject("node_info"),s=r.getJSONObject("sync_info");
        if(!CHAIN.equals(node.getString("network"))||!TransferApi.NODE.equals(node.getString("id"))||!"0".equals(r.getJSONObject("validator_info").getString("voting_power")))throw new IllegalStateException("Wrong chain ID");
        long age=Instant.now().getEpochSecond()-Instant.parse(s.getString("latest_block_time")).getEpochSecond();
        if(s.getBoolean("catching_up")||age>120||age< -60)throw new IllegalStateException("RPC syncing or stale blocks: "+s.getString("latest_block_height"));
        return node.getString("moniker")+" · block "+s.getString("latest_block_height");
    }
    static String balance(String rest,String address)throws Exception{
        if(!address.matches("aur1[qpzry9x8gf2tvdw0s3jn54khce6mua7l]{38}"))throw new IllegalArgumentException("Invalid address");
        JSONObject b=get(rest,"/cosmos/bank/v1beta1/balances/"+address+"/by_denom?denom=uaur").getJSONObject("balance");
        if(!"uaur".equals(b.getString("denom")))throw new IllegalStateException("Wrong denomination");
        BigInteger amount=new BigInteger(b.getString("amount"));if(amount.signum()<0)throw new IllegalStateException("Invalid balance");return new BigDecimal(amount,8).toPlainString()+" AUR";
    }
}
