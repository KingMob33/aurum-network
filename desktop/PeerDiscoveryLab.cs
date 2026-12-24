using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Globalization;
using System.IO;
using System.Net;
using System.Net.NetworkInformation;
using System.Security.Cryptography;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows.Forms;

// Separate network-only test form; no profile, wallet, keyring, signer, chat or staking access.
internal sealed class PeerDiscoveryLabForm : Form {
    private const string Chain="aurum-testnet-2";
    private const string BinarySha="46803381E1C9151E63BB0364E9F992C467C2C36E5028A17C030D0C745F965211";
    private const string GenesisSha="cfc0e1d7630db99a12ea6b6504e541aa0eaf6b51a1213d15685e42e77ca2af45";
    private const string G1Id="2802adaacb4b95d852f0304b8d2449885d61765d";
    private const string G2Id="9839a1d1a533f663ea922d0fadb5467d311a1e79";
    private const string G1Host="aurum-rpc.duckdns.org";
    private const string G1=G1Id+"@"+G1Host+":44656";
    private const string G2=G2Id+"@144.24.250.40:44656";
    private const string CinghialottoId="062f9f6dfc7677b11b774ab669b9b294f1972bf9";
    private const string Cinghialotto=CinghialottoId+"@194.135.84.156:44656";
    private readonly bool singleBootstrap;
    private const int P2P=46656, RPC=46657, GRPC=59103, MaxManual=4;
    private readonly string cli=Path.Combine(AppDomain.CurrentDomain.BaseDirectory,"aurumd-testnet2-windows-amd64.exe");
    private readonly string home=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
        "AurumDesktopTestnet2","peer-discovery-lab-v068",Guid.NewGuid().ToString("N"));
    private readonly List<string> manual=new List<string>();
    private readonly TextBox input=new TextBox(), details=new TextBox();
    private readonly ListBox candidates=new ListBox();
    private readonly Button add=new Button(), remove=new Button(), start=new Button(), stop=new Button(), refresh=new Button();
    private readonly Label summary=new Label();
    private readonly Timer timer=new Timer();
    private Process owned;
    private string nodeId="";
    private bool busy, polling, frozen;

    public PeerDiscoveryLabForm() : this(false) { }
    public PeerDiscoveryLabForm(bool singleBootstrap) {
        this.singleBootstrap=singleBootstrap;
        Text=singleBootstrap?"AURUM v0.6.8 | Cinghialotto-only PEX LAB | TESTNET-2":"AURUM v0.6.8 | Peer Discovery LAB | TESTNET-2 (no wallet operations)";
        ClientSize=new Size(1000,660); MinimumSize=new Size(800,580);
        BackColor=Color.FromArgb(18,20,24); ForeColor=Color.Gainsboro;
        Font=new Font("Segoe UI",10); StartPosition=FormStartPosition.CenterScreen;
        var root=new TableLayoutPanel{Dock=DockStyle.Fill,Padding=new Padding(16),ColumnCount=1,RowCount=7};
        foreach(int h in new[]{45,55,38,100,40,35})root.RowStyles.Add(new RowStyle(SizeType.Absolute,h));
        root.RowStyles.Add(new RowStyle(SizeType.Percent,100));
        root.Controls.Add(new Label{Text=singleBootstrap?"PEX TEST — SOLO CINGHIALOTTO":"SECURE MULTI-PEER — LAB isolato",Font=new Font("Segoe UI",19),ForeColor=Color.Goldenrod,Dock=DockStyle.Fill},0,0);
        root.Controls.Add(new Label{Text=singleBootstrap?"Nuova home e identita: solo Cinghialotto configurato. PEX attivo, max 10 outbound, 0 inbound. Nessun wallet o accesso a dati esistenti.":"Nuovo nodo TESTNET-2, PEX attivo, max 10 connessioni in uscita, 0 in entrata. Nessun accesso a wallet, chiavi o database esistenti. I candidati non conferiscono fiducia.",Dock=DockStyle.Fill},0,1);
        var entry=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=3,RowCount=1};
        entry.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100));entry.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,130));entry.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,100));
        input.Dock=DockStyle.Fill; input.MaxLength=100; input.Text=""; add.Text="Aggiungi"; remove.Text="Rimuovi";
        add.Dock=remove.Dock=DockStyle.Fill; entry.Controls.Add(input,0,0);entry.Controls.Add(add,1,0);entry.Controls.Add(remove,2,0);root.Controls.Add(entry,0,2);
        candidates.Dock=DockStyle.Fill; candidates.BackColor=Color.FromArgb(29,32,38);candidates.ForeColor=Color.Gainsboro;root.Controls.Add(candidates,0,3);
        var buttons=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=3,RowCount=1};
        for(int i=0;i<3;i++)buttons.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100f/3f));
        start.Text="Avvia LAB"; stop.Text="Ferma LAB"; refresh.Text="Aggiorna";start.Dock=stop.Dock=refresh.Dock=DockStyle.Fill;
        buttons.Controls.Add(start,0,0); buttons.Controls.Add(stop,1,0);buttons.Controls.Add(refresh,2,0);root.Controls.Add(buttons,0,4);
        summary.Dock=DockStyle.Fill; summary.Text=singleBootstrap?"In attesa. Nessun candidato manuale ammesso in questa prova.":"In attesa. Input: NodeID@IPv4:porta (solo IPv4 pubblici).";root.Controls.Add(summary,0,5);
        details.Dock=DockStyle.Fill;details.Multiline=true;details.ReadOnly=true;details.ScrollBars=ScrollBars.Vertical;details.BackColor=Color.FromArgb(29,32,38);details.ForeColor=Color.Gainsboro;details.Font=new Font("Consolas",10);root.Controls.Add(details,0,6);
        Controls.Add(root);
        add.Click+=delegate{try{AddCandidate();}catch(Exception ex){Report(ex);}};
        remove.Click+=delegate{if(!singleBootstrap&&!frozen&&candidates.SelectedIndex>=2){manual.RemoveAt(candidates.SelectedIndex-2);RenderCandidates();}};
        start.Click+=async delegate{try{await StartAsync();}catch(Exception ex){Report(ex);}};
        stop.Click+=async delegate{try{await StopAsync();}catch(Exception ex){Report(ex);}};
        refresh.Click+=async delegate{await PollAsync();};
        timer.Interval=4000;timer.Tick+=async delegate{await PollAsync();};timer.Start();
        FormClosing+=delegate(object sender,FormClosingEventArgs e){
            if(busy||polling||Running()){e.Cancel=true; summary.Text="Ferma il nodo LAB e attendi il completamento prima di chiudere.";return;}
            timer.Stop();if(owned!=null)owned.Dispose();
        };
        RenderCandidates();UpdateButtons();
    }
    private void Report(Exception ex){summary.Text="LAB: "+ex.Message;}
    private bool Running(){try{return owned!=null&&!owned.HasExited;}catch{return false;}}
    private void UpdateButtons(){bool running=Running();start.Enabled=!busy&&!polling&&!running;stop.Enabled=!busy&&!polling&&running;refresh.Enabled=!busy&&!polling&&running;add.Enabled=remove.Enabled=input.Enabled=!singleBootstrap&&!busy&&!frozen;}
    private void RenderCandidates(){candidates.Items.Clear();if(singleBootstrap){candidates.Items.Add("ONLY configured bootstrap: "+Cinghialotto);return;}candidates.Items.Add("Bootstrap 1 (pinned): "+G1);candidates.Items.Add("Bootstrap 2 (candidate): "+G2);foreach(var s in manual)candidates.Items.Add("Manual candidate: "+s);}
    private void AddCandidate(){
        if(singleBootstrap||frozen||busy)throw new Exception("Lista bloccata per questa sessione.");
        string candidate=PeerLabPolicy.ParseManual(input.Text);string id=candidate.Substring(0,40);
        if(id==G1Id||id==G2Id||manual.Exists(p=>p.Substring(0,40)==id))throw new Exception("Node ID duplicato.");
        if(manual.Count>=MaxManual)throw new Exception("Massimo 4 candidati manuali per sessione.");
        if(MessageBox.Show(this,"Aggiungere come candidato di trasporto non fidato?\n"+candidate,"Peer LAB",MessageBoxButtons.OKCancel)!=DialogResult.OK)return;
        manual.Add(candidate);input.Clear();RenderCandidates();
    }
    private static void VerifySha(string path,string expected){
        using(var sha=SHA256.Create())using(var file=File.OpenRead(path))
            if(!String.Equals(BitConverter.ToString(sha.ComputeHash(file)).Replace("-",""),expected,StringComparison.OrdinalIgnoreCase))
                throw new Exception("SHA256 errato: "+Path.GetFileName(path));
    }
    private static void RequireBootstrapDns(){
        var ips=Dns.GetHostAddresses(G1Host);
        if(ips.Length==0)throw new Exception("Gateway DNS non risolto.");
        foreach(var ip in ips)if(!PeerLabPolicy.IsPublicIPv4(ip))throw new Exception("Gateway DNS non pubblico.");
    }
    private static bool PortUsed(int port){foreach(var ep in IPGlobalProperties.GetIPGlobalProperties().GetActiveTcpListeners())if(ep.Port==port)return true;return false;}
    private void RequireNoOtherNodes(){
        var processes=Process.GetProcessesByName(Path.GetFileNameWithoutExtension(cli));
        try{if(processes.Length>0)throw new Exception("Ferma prima gli altri nodi AURUM dal rispettivo wallet.");}finally{foreach(var p in processes)p.Dispose();}
        if(PortUsed(P2P)||PortUsed(RPC)||PortUsed(GRPC))throw new Exception("Porta LAB occupata.");
    }
    private string RunCli(string args){
        VerifySha(cli,BinarySha);
        var startInfo=new ProcessStartInfo(cli,args){WorkingDirectory=Path.GetDirectoryName(cli),UseShellExecute=false,CreateNoWindow=true,RedirectStandardOutput=true,RedirectStandardError=true};
        using(var proc=Process.Start(startInfo)){
            if(proc==null)throw new Exception("Avvio CLI fallito.");
            var output=proc.StandardOutput.ReadToEndAsync();var error=proc.StandardError.ReadToEndAsync();
            if(!proc.WaitForExit(30000))throw new Exception("Timeout CLI LAB. Verifica il processo prima di riprovare.");
            if(!Task.WaitAll(new Task[]{output,error},3000)||proc.ExitCode!=0)throw new Exception("CLI LAB fallita.");
            return output.Result.Trim();
        }
    }
    private static string Q(string s){return "\"" + s + "\"";}
    private Dictionary<string,string> P2pPolicy(){
        var peers=singleBootstrap?new List<string>{Cinghialotto}:new List<string>{G1,G2};if(!singleBootstrap)peers.AddRange(manual);
        return new Dictionary<string,string>{
            {"laddr",Q("tcp://127.0.0.1:"+P2P)},{"external_address",Q("")},
            {"persistent_peers",Q(String.Join(",",peers))},{"seeds",Q("")},
            {"pex","true"},{"seed_mode","false"},{"max_num_inbound_peers","0"},
            {"max_num_outbound_peers","10"},{"addr_book_strict","true"},{"allow_duplicate_ip","false"},
            {"private_peer_ids",Q("")},{"unconditional_peer_ids",Q("")}
        };
    }
    private static void SetToml(string path,string section,string key,string value){
        string[] lines=File.ReadAllLines(path);string current="";int found=0;
        for(int i=0;i<lines.Length;i++){
            var m=Regex.Match(lines[i],@"^\s*\[([^\]]+)\]");if(m.Success)current=m.Groups[1].Value;
            if(current==section&&Regex.IsMatch(lines[i],@"^\s*"+Regex.Escape(key)+@"\s*=")){lines[i]=key+" = "+value;found++;}
        }
        if(found!=1)throw new Exception("Configurazione LAB inattesa: "+section+"/"+key);
        File.WriteAllLines(path,lines,new UTF8Encoding(false));
    }
    private static void VerifySection(string path,string target,Dictionary<string,string> expected){
        string section="";var found=new Dictionary<string,string>();
        foreach(var raw in File.ReadAllLines(path)){
            string line=raw.Trim();if(line.StartsWith("[")){section=line;continue;}
            if(section!=target||line.StartsWith("#"))continue;int i=line.IndexOf('=');if(i<0)continue;
            string key=line.Substring(0,i).Trim();
            if(!expected.ContainsKey(key))continue;
            if(found.ContainsKey(key))throw new Exception("Chiave duplicata: "+key);found.Add(key,line.Substring(i+1).Trim());
        }
        foreach(var kv in expected){string value;if(!found.TryGetValue(kv.Key,out value)||value!=kv.Value)throw new Exception("Policy LAB modificata: "+kv.Key);}
    }
    private void VerifyLab(){
        VerifySha(cli,BinarySha);VerifySha(Path.Combine(home,"config","genesis.json"),GenesisSha);
        string cfg=Path.Combine(home,"config","config.toml"),app=Path.Combine(home,"config","app.toml");
        VerifySection(cfg,"[p2p]",P2pPolicy());
        VerifySection(cfg,"[rpc]",new Dictionary<string,string>{{"laddr",Q("tcp://127.0.0.1:"+RPC)},{"unsafe","false"},{"pprof_laddr",Q("")}});
        VerifySection(app,"[grpc]",new Dictionary<string,string>{{"address",Q("127.0.0.1:"+GRPC)}});
        VerifySection(app,"[api]",new Dictionary<string,string>{{"enable","false"}});
        string id=RunCli("comet show-node-id --home "+Q(home));
        if(!Regex.IsMatch(id,@"^[a-f0-9]{40}$")||id!=nodeId)throw new Exception("Identita LAB inattesa.");
    }
    private void Initialize(){
        string genesis=Path.Combine(AppDomain.CurrentDomain.BaseDirectory,"genesis.json");
        VerifySha(genesis,GenesisSha);
        if(Directory.Exists(home))throw new Exception("Home LAB gia esistente.");
        Directory.CreateDirectory(Path.GetDirectoryName(home));
        RunCli("init AURUM-PEER-LAB --chain-id "+Chain+" --home "+Q(home));
        nodeId=RunCli("comet show-node-id --home "+Q(home));if(!Regex.IsMatch(nodeId,@"^[a-f0-9]{40}$"))throw new Exception("Node ID LAB non valido.");
        string cfg=Path.Combine(home,"config","config.toml"),app=Path.Combine(home,"config","app.toml");
        File.Copy(genesis,Path.Combine(home,"config","genesis.json"),true);
        foreach(var kv in P2pPolicy())SetToml(cfg,"p2p",kv.Key,kv.Value);
        SetToml(cfg,"rpc","laddr",Q("tcp://127.0.0.1:"+RPC));SetToml(cfg,"rpc","unsafe","false");SetToml(cfg,"rpc","pprof_laddr",Q(""));
        SetToml(app,"","minimum-gas-prices",Q("0.01uaur"));SetToml(app,"grpc","address",Q("127.0.0.1:"+GRPC));SetToml(app,"api","enable","false");
    }
    private async Task StartAsync(){
        if(busy||polling||Running())return;
        if(!frozen&&MessageBox.Show(this,"Creare un nuovo full node TESTNET-2 isolato? Consumera disco, rete e RAM. Il nodo esistente deve essere fermo.\n"+home,"AURUM LAB",MessageBoxButtons.OKCancel)!=DialogResult.OK)return;
        busy=true;frozen=true;UpdateButtons();
        try{
            summary.Text="Verifica prerequisiti...";
            await Task.Run(()=>{
                RequireNoOtherNodes();VerifySha(cli,BinarySha);if(!singleBootstrap)RequireBootstrapDns();
                if(new DriveInfo(Path.GetPathRoot(home)).AvailableFreeSpace<4L*1024*1024*1024)throw new Exception("Meno di 4 GiB liberi per il LAB.");
                if(!Directory.Exists(home))Initialize();
                VerifyLab();RequireNoOtherNodes();
            });
            if(owned!=null)owned.Dispose();
            owned=NodeConsole.Start(cli,home);summary.Text="LAB avviato. Attesa RPC e PEX...";
        }finally{busy=false;UpdateButtons();}
    }
    private async Task StopAsync(){
        if(busy||polling||!Running())return;
        busy=true;UpdateButtons();
        try{
            var proc=owned;
            await Task.Run(()=>{
                if(proc.HasExited)return;
                var si=new ProcessStartInfo(Application.ExecutablePath,"--signal-owned-node "+proc.Id.ToString(CultureInfo.InvariantCulture)){UseShellExecute=false,CreateNoWindow=true};
                using(var helper=Process.Start(si)){
                    if(helper==null||!helper.WaitForExit(5000)||helper.ExitCode!=0)throw new Exception("Arresto non confermato: usa Ctrl+C nella console del nodo LAB.");
                }
                if(!proc.WaitForExit(20000))throw new Exception("Nodo ancora in arresto.");
            });
            summary.Text="LAB fermato. Dati separati conservati.";
        }finally{busy=false;UpdateButtons();}
    }
    private static Dictionary<string,object> Obj(Dictionary<string,object> d,string key){
        object v;if(!d.TryGetValue(key,out v)||!(v is Dictionary<string,object>))throw new Exception("RPC: campo mancante "+key);return (Dictionary<string,object>)v;
    }
    private static string S(Dictionary<string,object> d,string key){object v;return d.TryGetValue(key,out v)&&v!=null?Convert.ToString(v,CultureInfo.InvariantCulture):"";}
    private static Dictionary<string,object> Get(string path){
        var request=(HttpWebRequest)WebRequest.Create("http://127.0.0.1:"+RPC+path);request.Proxy=null;request.Timeout=4000;request.ReadWriteTimeout=4000;request.AllowAutoRedirect=false;
        using(var response=request.GetResponse())using(var reader=new StreamReader(response.GetResponseStream())){
            var root=new JavaScriptSerializer{MaxJsonLength=2000000}.DeserializeObject(reader.ReadToEnd()) as Dictionary<string,object>;
            if(root==null)throw new Exception("RPC non valido.");return Obj(root,"result");
        }
    }
    private async Task PollAsync(){
        if(busy||polling||!Running())return;
        polling=true;UpdateButtons();
        try{
            var snapshot=await Task.Run(()=>{
                var status=Get("/status");var info=Obj(status,"node_info");
                if(S(info,"network")!=Chain||S(info,"id")!=nodeId||S(info,"moniker")!="AURUM-PEER-LAB"||S(Obj(status,"validator_info"),"voting_power")!="0")throw new Exception("Identita RPC LAB non corrispondente.");
                var sync=Obj(status,"sync_info");var net=Get("/net_info");
                var b=new StringBuilder();b.AppendLine("Chain: "+Chain+" | NODE LAB: "+nodeId);b.AppendLine("Height: "+S(sync,"latest_block_height")+" | Catching up: "+S(sync,"catching_up"));
                b.AppendLine("Connected peers reported: "+S(net,"n_peers"));b.AppendLine("PEX requested: true | max outbound: 10 | inbound: 0");if(singleBootstrap)b.AppendLine("Only configured bootstrap: Cinghialotto");int discovered=0;
                object value;var peers=net.TryGetValue("peers",out value)?value as object[]:null;
                if(peers!=null)foreach(var item in peers){
                    var peer=item as Dictionary<string,object>;if(peer==null)continue;
                    var ni=Obj(peer,"node_info");string id=S(ni,"id"),remote=S(peer,"remote_ip");IPAddress ip;
                    bool valid=S(ni,"network")==Chain&&Regex.IsMatch(id,@"^[a-f0-9]{40}$")&&IPAddress.TryParse(remote,out ip)&&PeerLabPolicy.IsPublicIPv4(ip)&&String.Equals(S(peer,"is_outbound"),"True",StringComparison.OrdinalIgnoreCase);
                    string type;
                    if(!valid)type="UNVERIFIED";
                    else if(singleBootstrap)type=id==CinghialottoId?"BOOTSTRAP-CINGHIALOTTO":(id==G1Id||id==G2Id?"UNCONFIGURED-KNOWN-ID":"UNCONFIGURED");
                    else type=id==G1Id?"BOOTSTRAP-1":id==G2Id?"BOOTSTRAP-2":manual.Exists(p=>p.StartsWith(id+"@",StringComparison.Ordinal))?"MANUAL":"DISCOVERED";
                    if(type=="DISCOVERED"||type.StartsWith("UNCONFIGURED",StringComparison.Ordinal))discovered++;
                    b.AppendLine(type+" | "+id+" | "+remote);
                }
                b.AppendLine("Other/discovered connections: "+discovered+" (transport only; no wallet trust granted)");b.AppendLine("LAB HOME: "+home);return b.ToString();
            });
            details.Text=snapshot;summary.Text="RPC LAB verificato. Nessuna operazione wallet abilitata.";
        }catch(Exception ex){summary.Text="RPC LAB in attesa/non verificato: "+ex.Message;}
        finally{polling=false;UpdateButtons();}
    }
}

internal static class PeerLabPolicy {
    // Pure offline policy smoke test. No DNS, HTTP, filesystem or daemon access.
    internal static int SelfTest(){
        string id="9839a1d1a533f663ea922d0fadb5467d311a1e79";
        try{
            if(ParseManual(id+"@144.24.250.40:44656")!=id+"@144.24.250.40:44656")return 10;
            if(ParseManual(id.ToUpperInvariant()+"@144.24.250.40:44656")!=id+"@144.24.250.40:44656")return 11;
            string[] rejected={id+"@127.0.0.1:44656",id+"@192.168.1.1:44656",id+"@10.0.0.1:44656",
                id+"@100.64.0.1:44656",id+"@169.254.0.1:44656",id+"@198.51.100.3:44656",
                id+"@203.0.113.1:44656",id+"@144.24.250.40:0",id+"@144.24.250.40:65536",
                id+"@144.024.250.40:44656","144.24.250.40:44656","bad@144.24.250.40:44656",
                id+"@localhost:44656",id+"@144.24.250.40:44656,evil"};
            foreach(var value in rejected){bool accepted=true;try{ParseManual(value);}catch{accepted=false;}if(accepted)return 12;}
            return 0;
        }catch{return 13;}
    }
    internal static bool IsPublicIPv4(IPAddress ip){
        if(ip==null||ip.AddressFamily!=System.Net.Sockets.AddressFamily.InterNetwork)return false;
        var b=ip.GetAddressBytes();
        if(b[0]==0||b[0]==10||b[0]==127||b[0]>=224)return false;
        if(b[0]==100&&b[1]>=64&&b[1]<=127)return false;
        if(b[0]==169&&b[1]==254)return false;
        if(b[0]==172&&b[1]>=16&&b[1]<=31)return false;
        if(b[0]==192&&(b[1]==168||b[1]==0||b[1]==88&&b[2]==99))return false;
        if(b[0]==198&&(b[1]==18||b[1]==19||b[1]==51&&b[2]==100))return false;
        if(b[0]==203&&b[1]==0&&b[2]==113)return false;
        return true;
    }
    internal static string ParseManual(string text){
        if(text==null)throw new Exception("Endpoint mancante.");
        var m=Regex.Match(text.Trim(),@"^([a-fA-F0-9]{40})@([0-9]{1,3}(?:\.[0-9]{1,3}){3}):([0-9]{1,5})$");
        if(!m.Success)throw new Exception("Formato richiesto: NodeID@IPv4:porta.");
        IPAddress ip;int port;
        if(!IPAddress.TryParse(m.Groups[2].Value,out ip)||ip.ToString()!=m.Groups[2].Value||!IsPublicIPv4(ip)||
            !Int32.TryParse(m.Groups[3].Value,NumberStyles.None,CultureInfo.InvariantCulture,out port)||port<1||port>65535)
            throw new Exception("IPv4 pubblico e porta valida richiesti.");
        return m.Groups[1].Value.ToLowerInvariant()+"@"+ip+":"+port.ToString(CultureInfo.InvariantCulture);
    }
}
