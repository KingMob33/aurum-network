using System;
using System.Collections.Generic;
using System.Globalization;
using System.IO;
using System.Net;
using System.Text.RegularExpressions;

// Local configuration policy. Discovery and wallet authorization are separate.
internal static class SecureWalletPeerPolicy {
    internal const string G1Id="2802adaacb4b95d852f0304b8d2449885d61765d";
    internal const string G2Id="9839a1d1a533f663ea922d0fadb5467d311a1e79";
    internal const string DiscoveryId="062f9f6dfc7677b11b774ab669b9b294f1972bf9";
    internal const string G1=G1Id+"@144.24.241.73:44656";
    internal const string G2=G2Id+"@144.24.250.40:44656";
    internal const string Discovery=DiscoveryId+"@194.135.84.156:44656";
    internal const int MaxManual=4, ConnectionBudget=10;
    private static readonly string[] Bootstrap={G1,G2,Discovery};
    internal static string Q(string value){return "\""+value+"\"";}
    private static string Id(string endpoint){return endpoint.Substring(0,40);}
    private static string IP(string endpoint){return endpoint.Substring(41,endpoint.LastIndexOf(':')-41);}

    // Canonical, public IPv4 only. Never interpolate raw user input in TOML or a command.
    internal static List<string> ValidateManual(IEnumerable<string> entries,string self){
        var result=new List<string>();
        var ids=new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        var ips=new HashSet<string>(StringComparer.Ordinal);
        foreach(var peer in Bootstrap){ids.Add(Id(peer));ips.Add(IP(peer));}
        if(!String.IsNullOrEmpty(self))ids.Add(self);
        foreach(var raw in entries){
            string peer=PeerLabPolicy.ParseManual(raw);
            if(result.Count>=MaxManual)throw new Exception("Massimo 4 candidati manuali.");
            if(!ids.Add(Id(peer))||!ips.Add(IP(peer)))throw new Exception("Node ID o IPv4 duplicato oppure identita locale.");
            result.Add(peer);
        }
        return result;
    }
    internal static string Persistent(IEnumerable<string> manual){
        var list=new List<string>(Bootstrap);list.AddRange(ValidateManual(manual,""));
        return String.Join(",",list);
    }
    // Reserve a slot per persistent peer: conservative configured budget, not a proven
    // hard runtime cap. CometBFT behavior must also be verified during live QA.
    internal static int OutboundTarget(int manualCount){
        if(manualCount<0||manualCount>MaxManual)throw new Exception("Numero candidati inatteso.");
        return ConnectionBudget-Bootstrap.Length-manualCount;
    }
    internal static Dictionary<string,string> P2p(IEnumerable<string> manual){
        var list=ValidateManual(manual,"");
        return new Dictionary<string,string>{
            {"laddr",Q("tcp://127.0.0.1:45656")},{"external_address",Q("")},
            {"persistent_peers",Q(Persistent(list))},{"seeds",Q("")},
            {"addr_book_file",Q("config/addrbook.json")},{"addr_book_strict","true"},
            {"max_num_inbound_peers","0"},{"max_num_outbound_peers",OutboundTarget(list.Count).ToString(CultureInfo.InvariantCulture)},
            {"pex","true"},{"seed_mode","false"},{"allow_duplicate_ip","false"},
            {"private_peer_ids",Q("")},{"unconditional_peer_ids",Q("")}
        };
    }
    internal static Dictionary<string,string> Rpc(){
        return new Dictionary<string,string>{{"laddr",Q("tcp://127.0.0.1:45657")},{"unsafe","false"},{"pprof_laddr",Q("")},{"grpc_laddr",Q("")},{"cors_allowed_origins","[]"}};
    }
    internal static Dictionary<string,string> Root(string moniker){
        return new Dictionary<string,string>{{"moniker",Q(moniker)},{"genesis_file",Q("config/genesis.json")},
            {"node_key_file",Q("config/node_key.json")},{"priv_validator_key_file",Q("config/priv_validator_key.json")},
            {"priv_validator_state_file",Q("data/priv_validator_state.json")},{"priv_validator_laddr",Q("")},{"db_dir",Q("data")}};
    }
    // Deliberately accepts only the canonical textual representation of protected keys.
    // Duplicate protected keys or sections are rejected, not silently overwritten.
    internal static Dictionary<string,string> ReadSection(IEnumerable<string> lines,string target){
        string section="";var found=new Dictionary<string,string>(StringComparer.Ordinal);
        bool seen=target=="";
        foreach(var raw in lines){
            string line=raw.Trim();if(line.Length==0||line.StartsWith("#",StringComparison.Ordinal))continue;
            if(line.StartsWith("[",StringComparison.Ordinal)){
                var m=Regex.Match(line,@"^\[([^\]]+)\]\s*(?:#.*)?$");
                section=m.Success?m.Groups[1].Value:"!other!";
                if(section==target){if(seen)throw new Exception("Sezione duplicata: "+target);seen=true;}
                continue;
            }
            if(section!=target)continue;
            int pos=line.IndexOf('=');if(pos<0)continue;
            string key=line.Substring(0,pos).Trim();
            if(!Regex.IsMatch(key,@"^[A-Za-z0-9_-]+$"))throw new Exception("Chiave TOML non canonica nella sezione "+target);
            if(found.ContainsKey(key))throw new Exception("Chiave duplicata: "+target+"/"+key);
            found.Add(key,line.Substring(pos+1).Trim());
        }
        if(!seen)throw new Exception("Sezione mancante: "+target);
        return found;
    }
    internal static void RequireValues(Dictionary<string,string> actual,Dictionary<string,string> expected){
        foreach(var item in expected){string value;if(!actual.TryGetValue(item.Key,out value)||value!=item.Value)
            throw new Exception("Policy Secure Multi-Peer modificata o inattesa: "+item.Key);}
    }
    internal static List<string> ReadManual(Dictionary<string,string> p2p,string self){
        string value;
        if(!p2p.TryGetValue("persistent_peers",out value)||value.Length<2||value[0]!='"'||value[value.Length-1]!='"')
            throw new Exception("Lista persistent_peers non valida.");
        var entries=value.Substring(1,value.Length-2).Split(',');
        if(entries.Length<Bootstrap.Length||entries.Length>Bootstrap.Length+MaxManual)throw new Exception("Numero persistent_peers inatteso.");
        for(int i=0;i<Bootstrap.Length;i++)if(entries[i]!=Bootstrap[i])throw new Exception("Bootstrap protetto modificato.");
        var list=new List<string>();for(int i=Bootstrap.Length;i<entries.Length;i++)list.Add(entries[i]);
        var canonical=ValidateManual(list,self);
        RequireValues(p2p,P2p(canonical));
        return canonical;
    }
    internal static List<string> VerifyConfig(string[] config,string[] app,string moniker,string self){
        RequireValues(ReadSection(config,""),Root(moniker));
        RequireValues(ReadSection(config,"rpc"),Rpc());
        RequireValues(ReadSection(config,"statesync"),new Dictionary<string,string>{{"enable","false"}});
        RequireValues(ReadSection(config,"instrumentation"),new Dictionary<string,string>{{"prometheus","false"}});
        RequireValues(ReadSection(app,""),new Dictionary<string,string>{{"minimum-gas-prices",Q("0.01uaur")}});
        RequireValues(ReadSection(app,"grpc"),new Dictionary<string,string>{{"address",Q("127.0.0.1:59093")}});
        RequireValues(ReadSection(app,"api"),new Dictionary<string,string>{{"enable","false"}});
        return ReadManual(ReadSection(config,"p2p"),self);
    }
    internal static bool TrustedGateway(string id,string network,string outbound,string remote,IPAddress[] allowed){
        IPAddress ip;
        return allowed!=null&&String.Equals(id,G1Id,StringComparison.OrdinalIgnoreCase)&&network=="aurum-testnet-2"&&
            String.Equals(outbound,"True",StringComparison.OrdinalIgnoreCase)&&IPAddress.TryParse(remote,out ip)&&
            PeerLabPolicy.IsPublicIPv4(ip)&&Array.IndexOf(allowed,ip)>=0;
    }
    internal static bool Fresh(DateTimeOffset now,DateTimeOffset last){
        double age=(now-last).TotalSeconds;return age>=-30&&age<=120;
    }
    private static bool Reject(Action action){try{action();return false;}catch{return true;}}
    internal static int SelfTest(){
        try{
            var manual=new List<string>();
            string good="aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa@8.8.4.4:44656";
            manual.Add(good);
            var p=P2p(manual);
            if(ReadManual(p,"").Count!=1||p["max_num_outbound_peers"]!="6")return 21;
            if(OutboundTarget(0)!=7||OutboundTarget(4)!=3)return 22;
            if(!Reject(()=>ValidateManual(new[]{good,good},""))||
                !Reject(()=>ValidateManual(new[]{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa@127.0.0.1:44656"},""))||
                !Reject(()=>ValidateManual(new[]{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa@144.24.241.73:44656"},""))||
                !Reject(()=>ValidateManual(new[]{good},"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")))return 23;
            if(!Reject(()=>ValidateManual(new[]{G1},""))||
                !Reject(()=>ValidateManual(new[]{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa@8.8.4.4:0"},"")))return 24;
            foreach(var changed in new[]{new[]{"pex","false"},new[]{"addr_book_strict","false"},new[]{"seeds",Q(G2)},
                new[]{"seed_mode","true"},new[]{"max_num_inbound_peers","1"},new[]{"max_num_outbound_peers","99"},
                new[]{"unconditional_peer_ids",Q(G2Id)},new[]{"laddr",Q("tcp://0.0.0.0:45656")},
                new[]{"allow_duplicate_ip","true"},new[]{"persistent_peers",Q(G2+","+G1+","+Discovery)}}){
                var altered=new Dictionary<string,string>(p);altered[changed[0]]=changed[1];
                if(!Reject(()=>ReadManual(altered,"")))return 25;
            }
            if(!Reject(()=>ReadSection(new[]{"[p2p]","pex = true","pex = false"},"p2p"))||
                !Reject(()=>ReadSection(new[]{"[p2p]","pex = true","[p2p]","pex = true"},"p2p")))return 26;
            var cfg=new List<string>();foreach(var kv in Root("AW-12345678"))cfg.Add(kv.Key+" = "+kv.Value);
            cfg.Add("[p2p]");foreach(var kv in p)cfg.Add(kv.Key+" = "+kv.Value);
            cfg.Add("[rpc]");foreach(var kv in Rpc())cfg.Add(kv.Key+" = "+kv.Value);
            cfg.Add("[statesync]");cfg.Add("enable = false");
            cfg.Add("[instrumentation]");cfg.Add("prometheus = false");
            var app=new[]{"minimum-gas-prices = \"0.01uaur\"","[grpc]","address = \"127.0.0.1:59093\"","[api]","enable = false"};
            if(VerifyConfig(cfg.ToArray(),app,"AW-12345678","").Count!=1)return 27;
            if(!Reject(()=>VerifyConfig(cfg.ToArray(),new[]{"minimum-gas-prices = \"0.01uaur\"","[grpc]","address = \"0.0.0.0:59093\"","[api]","enable = false"},"AW-12345678","")))return 28;
            if(!Reject(()=>VerifyConfig(cfg.ToArray(),new[]{"minimum-gas-prices = \"0.01uaur\"","[grpc]","address = \"127.0.0.1:59093\"","[api]","enable = true"},"AW-12345678","")))return 29;
            foreach(var tamper in new[]{"laddr = "+Q("tcp://0.0.0.0:45657"),"unsafe = true","grpc_laddr = "+Q("tcp://0.0.0.0:9091"),"cors_allowed_origins = [\"*\"]"}){
                var altered=new List<string>(cfg);int i=altered.IndexOf("[rpc]")+1;string key=tamper.Split('=')[0].Trim();
                for(;i<altered.Count&&!altered[i].StartsWith("[");i++)if(altered[i].StartsWith(key+" = ",StringComparison.Ordinal)){altered[i]=tamper;break;}
                if(!Reject(()=>VerifyConfig(altered.ToArray(),app,"AW-12345678","")))return 32;
            }
            var ips=new[]{IPAddress.Parse("144.24.241.73")};
            if(!TrustedGateway(G1Id,"aurum-testnet-2","True","144.24.241.73",ips)||
                TrustedGateway(G2Id,"aurum-testnet-2","True","144.24.241.73",ips)||
                TrustedGateway(DiscoveryId,"aurum-testnet-2","True","144.24.241.73",ips)||
                TrustedGateway(G1Id,"other-chain","True","144.24.241.73",ips)||
                TrustedGateway(G1Id,"aurum-testnet-2","False","144.24.241.73",ips)||
                TrustedGateway(G1Id,"aurum-testnet-2","True","144.24.250.40",ips)||
                TrustedGateway(G1Id,"aurum-testnet-2","True","144.24.241.73",null))return 30;
            var now=DateTimeOffset.UtcNow;
            if(!Fresh(now,now.AddSeconds(-120))||Fresh(now,now.AddSeconds(-121))||Fresh(now,now.AddSeconds(31)))return 31;
            return PeerLabPolicy.SelfTest();
        }catch{return 39;}
    }
}
