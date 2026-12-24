using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Globalization;
using System.IO;
using System.Net;
using System.Net.NetworkInformation;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using System.ComponentModel;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows.Forms;

internal static class Program {
    [STAThread] private static int Main(string[] args) {
        if(args.Length==1 && args[0]=="--peer-policy-selftest") return PeerLabPolicy.SelfTest();
        if(args.Length==1 && args[0]=="--secure-peer-policy-selftest") return SecureWalletPeerPolicy.SelfTest();
        // Read-only validation of a cold migration staging directory. No wallet is constructed.
        if(args.Length==3 && args[0]=="--sync011-verify-staging") return WalletForm.VerifySync011Staging(args[1],args[2]);
        int pid;
        if(args.Length==2 && args[0]=="--signal-owned-node" && Int32.TryParse(args[1],out pid)) return NodeConsole.Signal(pid);
        bool first;
        using(var mutex=new System.Threading.Mutex(true,"Local\\AurumDesktopTestnet2V01",out first)) {
            if(!first) { MessageBox.Show(UiLang.T("Un wallet AURUM e' gia aperto.")); return 1; }
            Application.EnableVisualStyles();
            Application.SetCompatibleTextRenderingDefault(false);
            // Explicit, isolated peer discovery lab. No WalletForm is constructed in this mode.
            if(args.Length==1 && args[0]=="--peer-discovery-lab") Application.Run(new PeerDiscoveryLabForm());
            else if(args.Length==1 && args[0]=="--peer-discovery-cinghialotto-only") Application.Run(new PeerDiscoveryLabForm(true));
            else if(args.Length==0 || (args.Length==1 && args[0]=="--wallet-secure-multipeer")) {
                var notice=UiLang.Pick("Candidato v0.6.8 SYNC-011 TESTNET-2. Nodo replay migrato, PEX attivo. Il wallet richiede ancora il gateway fidato. Nessuna inizializzazione di un database vuoto. Continuare?","v0.6.8 SYNC-011 TESTNET-2 candidate. Migrated replay node, PEX enabled. Wallet still requires the trusted gateway. No empty database initialization. Continue?","Candidato v0.6.8 SYNC-011 TESTNET-2. Nodo replay migrado, PEX activo. Se sigue requiriendo el gateway de confianza. Sin inicializacion de base de datos vacia. Continuar?");
                if(MessageBox.Show(notice,"AURUM",MessageBoxButtons.OKCancel,MessageBoxIcon.Information)!=DialogResult.OK)return 2;
                Application.Run(new WalletForm());
            } else { MessageBox.Show("Build Secure Multi-Peer: --wallet-secure-multipeer, --peer-discovery-lab oppure --peer-discovery-cinghialotto-only."); return 2; }
        }
        return 0;
    }
}

internal sealed partial class WalletForm : Form {
    private static readonly Color Bg = Color.FromArgb(18,20,24), PanelBg = Color.FromArgb(29,32,38), Gold = Color.FromArgb(220,188,113), Fg = Color.FromArgb(235,235,237), Muted = Color.FromArgb(164,171,181);
    private const string Chain = "aurum-testnet-2", Rpc = "tcp://127.0.0.1:45657", Http = "http://127.0.0.1:45657";
    private const decimal AurScale = 100000000m, Fee = 10000m;
    private readonly string cli = Path.Combine(AppDomain.CurrentDomain.BaseDirectory, "aurumd-testnet2-windows-amd64.exe");
    private readonly string profile = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "AurumDesktopTestnet2", "profile.json");
    private readonly TextBox alias = new TextBox(), address = new TextBox(), destination = new TextBox(), amount = new TextBox(), hash = new TextBox();
    private readonly Label balance = new Label(), status = new Label();
    private Label balanceCaption;
    private Button refreshButton;
    private const int BalanceRefreshSeconds=15;
    private bool balanceRefreshRunning, nodeOnline;
    private long balanceEpoch, nodeEpoch;
    private string balanceNote=UiLang.T("in attesa"), liveNode=UiLang.T("Nodo in verifica");
    private readonly TextBox receipt = new TextBox(), validators = new TextBox();
    private readonly List<Button> actions = new List<Button>();
    private bool busy;
    private string NodeId="";
    private string nodeMoniker="AW-WAN";
    private const string GenesisSha="cfc0e1d7630db99a12ea6b6504e541aa0eaf6b51a1213d15685e42e77ca2af45";
    private readonly string nodeHome=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),"AurumDesktopTestnet2","wan-node-secure-v068-sync011");
    private readonly List<string> pendingSecurePeers=new List<string>();
    // Paperotta: restricted testnet pilot. The public gateway identity remains pinned.
    private const string PublicGatewayHost="aurum-rpc.duckdns.org";
    private const string PublicGatewayPeerId=SecureWalletPeerPolicy.G1Id;
    private const int PublicGatewayPort=44656;

    private static bool IsPublicIPv4(IPAddress ip) {
        if(ip.AddressFamily!=System.Net.Sockets.AddressFamily.InterNetwork)return false;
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
    private static IPAddress[] RequirePublicGateway() {
        if(PublicGatewayPort<1||PublicGatewayPort>65535||
           !Regex.IsMatch(PublicGatewayPeerId,@"^[a-f0-9]{40}$")||
           !Regex.IsMatch(PublicGatewayHost,@"^[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?$")||
           PublicGatewayHost.IndexOf('.')<0||
           Uri.CheckHostName(PublicGatewayHost)!=UriHostNameType.Dns||
           PublicGatewayHost.EndsWith(".invalid",StringComparison.OrdinalIgnoreCase))
            throw new Exception(UiLang.T("Gateway pubblico non configurato: avvio e operazioni di rete bloccati."));
        var ips=Dns.GetHostAddresses(PublicGatewayHost);
        if(ips.Length==0)throw new Exception(UiLang.T("Gateway pubblico: DNS senza indirizzi."));
        foreach(var ip in ips)if(!IsPublicIPv4(ip))throw new Exception(UiLang.T("Gateway pubblico: richiesto un endpoint DNS con soli IPv4 pubblici."));
        return ips;
    }
    private static bool IsTrustedGatewayPeer(Dictionary<string,object> peer,IPAddress[] allowedIps) {
        var info=D(peer,"node_info");
        return SecureWalletPeerPolicy.TrustedGateway(S(info,"id"),S(info,"network"),S(peer,"is_outbound"),S(peer,"remote_ip"),allowedIps);
    }
    private const string BinarySha="46803381E1C9151E63BB0364E9F992C467C2C36E5028A17C030D0C745F965211";
    private readonly Label nodeSummary=new Label();
    private readonly TextBox nodeDetails=new TextBox();
    private readonly Timer nodeTimer=new Timer();
    private Button startNode, stopNode, pollNode;
    private Process ownedNode;
    private bool nodeOperation, polling, closing;
    private bool endpointResponds;
    private DateTime lastAutoAttempt=DateTime.MinValue;
    private bool blockedPort;
    private string startupError="";
    private string storageStatus=UiLang.T("Non ancora misurato");
    private DateTime storageMeasured=DateTime.MinValue;
    private readonly JavaScriptSerializer json = new JavaScriptSerializer { MaxJsonLength = 8000000 };

    public WalletForm() {
        Text = "AURUM Desktop v0.6.8 Secure Multi-Peer | SYNC-011 | Testnet 2"; ClientSize = new Size(1180,780); MinimumSize = new Size(1060,760);
        StartPosition = FormStartPosition.CenterScreen; BackColor=Bg; ForeColor=Fg; Font=new Font("Segoe UI",10); AutoScaleMode=AutoScaleMode.Dpi;
        var root = new TableLayoutPanel { Dock=DockStyle.Fill, BackColor=Bg, Padding=new Padding(16,12,16,10), ColumnCount=1, RowCount=5 };
        root.RowStyles.Add(new RowStyle(SizeType.Absolute,60)); root.RowStyles.Add(new RowStyle(SizeType.Absolute,94)); root.RowStyles.Add(new RowStyle(SizeType.Absolute,95)); root.RowStyles.Add(new RowStyle(SizeType.Percent,100)); root.RowStyles.Add(new RowStyle(SizeType.Absolute,32)); root.Margin=new Padding(0);
        var header = new TableLayoutPanel { Dock=DockStyle.Fill, BackColor=Bg, ColumnCount=1, RowCount=2, Margin=new Padding(0), Padding=new Padding(0) };
        header.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100));
        header.RowStyles.Add(new RowStyle(SizeType.Percent,58)); header.RowStyles.Add(new RowStyle(SizeType.Percent,42));
        shellHeading=L(UiLang.T("DASHBOARD"),19,Gold); header.Controls.Add(shellHeading,0,0);
        header.Controls.Add(L(UiLang.Pick("v0.6.8 Secure Multi-Peer  •  TESTNET 2 — monete senza valore reale","v0.6.8 Secure Multi-Peer  •  TESTNET 2 — no real value","v0.6.8 Secure Multi-Peer  •  TESTNET 2 — monedas sin valor real"),10,Muted),0,1);
        root.Controls.Add(header,0,0);
        var prof = new TableLayoutPanel { Dock=DockStyle.Fill, BackColor=PanelBg, Padding=new Padding(12), ColumnCount=4, RowCount=2 };
        prof.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,100)); prof.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100)); prof.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,150)); prof.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,150));
        prof.RowStyles.Add(new RowStyle(SizeType.Percent,50)); prof.RowStyles.Add(new RowStyle(SizeType.Percent,50));
        prof.Controls.Add(L(UiLang.T("Alias locale"),10,Muted),0,0); StyleInput(alias); alias.MaxLength=40; prof.Controls.Add(alias,1,0);
        prof.Controls.Add(B(UiLang.T("Crea wallet"),delegate { CreateWallet(); }),2,0); prof.Controls.Add(B(UiLang.T("Mostra indirizzo"),delegate { ShowAddress(); }),3,0);
        prof.Controls.Add(L(UiLang.T("Indirizzo AUR"),10,Muted),0,1); StyleInput(address); address.MaxLength=90; prof.Controls.Add(address,1,1);
        prof.Controls.Add(B(UiLang.T("Salva profilo"),delegate { SaveProfile(true); }),2,1); prof.Controls.Add(B(UiLang.T("Copia indirizzo"),delegate { CopyAddress(); }),3,1); root.Controls.Add(prof,0,1);
        var balPanel=new TableLayoutPanel { Dock=DockStyle.Fill, BackColor=PanelBg, Padding=new Padding(16,9,12,9), ColumnCount=2, RowCount=2, Margin=new Padding(3,8,3,8) };
        balPanel.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100)); balPanel.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,170)); balPanel.RowStyles.Add(new RowStyle(SizeType.Absolute,24)); balPanel.RowStyles.Add(new RowStyle(SizeType.Percent,100));
        balanceCaption=L(UiLang.T("SALDO / AUR | Nodo in verifica"),10,Muted); balPanel.Controls.Add(balanceCaption,0,0); balPanel.SetColumnSpan(balanceCaption,2); balance.Text="— AUR"; balance.Font=new Font("Segoe UI",27,FontStyle.Bold); balance.ForeColor=Gold; balance.Dock=DockStyle.Fill; balPanel.Controls.Add(balance,0,1);
        refreshButton=B(UiLang.T("Aggiorna saldo"),delegate { RefreshBalance(); }); balPanel.Controls.Add(refreshButton,1,1); root.Controls.Add(balPanel,0,2);
        var tabs=new PageDeck { Dock=DockStyle.Fill, Font=new Font("Segoe UI",10), Margin=new Padding(0) };
        var send=Tab(UiLang.T("Invia / Ricevi")); var tx=Tab(UiLang.T("Verifica transazione")); var stake=Tab(UiLang.T("AURUM Nodes")); var nodeTab=Tab("Full Node WAN"); var walletTab=Tab(UiLang.T("Sicurezza")); var chatTab=Tab(UiLang.T("Chat P2P")); var history=Tab(UiLang.T("Storico AUR")); var staking=Tab("Staking"); var economics=Tab("Tokenomics"); var home=Tab(UiLang.T("Dashboard")); tabs.TabPages.AddRange(new[]{home,send,chatTab,history,staking,economics,tx,stake,nodeTab,walletTab}); BuildChatTab(chatTab); BuildHistoryTab(tabs,history,tx); BuildStakingTab(tabs,staking,tx); BuildEconomicsTab(tabs,economics); root.Controls.Add(tabs,0,3);
        var sendLayout=new TableLayoutPanel { Dock=DockStyle.Fill, Padding=new Padding(16), ColumnCount=2, RowCount=6, BackColor=PanelBg };
        sendLayout.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,125)); sendLayout.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100));
        foreach(int h in new[]{36,36,32,44,42}) sendLayout.RowStyles.Add(new RowStyle(SizeType.Absolute,h)); sendLayout.RowStyles.Add(new RowStyle(SizeType.Percent,100));
        sendLayout.Controls.Add(L(UiLang.T("Destinatario"),10,Muted),0,0); StyleInput(destination); destination.MaxLength=90; sendLayout.Controls.Add(destination,1,0);
        sendLayout.Controls.Add(L(UiLang.T("Importo AUR"),10,Muted),0,1); StyleInput(amount); amount.MaxLength=24; sendLayout.Controls.Add(amount,1,1);
        var fee=L(UiLang.T("Fee fissa di test: 0,0001 AUR  •  Gas limit: 200.000"),10,Muted); sendLayout.Controls.Add(fee,1,2);
        var sb=B(UiLang.T("Rivedi e firma"),delegate { Send(); }); sendLayout.Controls.Add(sb,1,3);
        var receiveQr=B(UiLang.T("Ricevi / QR Code"),delegate { ShowReceiveQr(); }); sendLayout.Controls.Add(receiveQr,0,4); sendLayout.SetColumnSpan(receiveQr,2);
        var warn=L(UiLang.T("Firma locale con password. Controlla mittente, destinatario, importo e fee. Mantieni Full Node WAN attivo. Non usare fondi reali."),10,Muted); sendLayout.Controls.Add(warn,0,5); sendLayout.SetColumnSpan(warn,2); send.Controls.Add(sendLayout);
        var txLayout=new TableLayoutPanel { Dock=DockStyle.Fill, Padding=new Padding(16), ColumnCount=2, RowCount=3, BackColor=PanelBg };
        txLayout.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100)); txLayout.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,145)); txLayout.RowStyles.Add(new RowStyle(SizeType.Absolute,30)); txLayout.RowStyles.Add(new RowStyle(SizeType.Absolute,42)); txLayout.RowStyles.Add(new RowStyle(SizeType.Percent,100));
        var txHint=L(UiLang.T("Il txhash viene inserito automaticamente dopo l'invio. Puoi anche incollarne uno."),10,Muted); txLayout.Controls.Add(txHint,0,0); txLayout.SetColumnSpan(txHint,2);
        StyleInput(hash); hash.MaxLength=64; txLayout.Controls.Add(hash,0,1); txLayout.Controls.Add(B(UiLang.T("Verifica on-chain"),delegate { VerifyTx(); }),1,1);
        StyleOutput(receipt); txLayout.Controls.Add(receipt,0,2); txLayout.SetColumnSpan(receipt,2); tx.Controls.Add(txLayout);
        var stLayout=new TableLayoutPanel { Dock=DockStyle.Fill, Padding=new Padding(16), ColumnCount=1, RowCount=3, BackColor=PanelBg };
        stLayout.RowStyles.Add(new RowStyle(SizeType.Absolute,40)); stLayout.RowStyles.Add(new RowStyle(SizeType.Absolute,34)); stLayout.RowStyles.Add(new RowStyle(SizeType.Percent,100));
        stLayout.Controls.Add(B(UiLang.T("Leggi validatori attivi"),delegate { RefreshValidators(); }),0,0); stLayout.Controls.Add(L(UiLang.T("Consultazione del set di consenso. Per deleghe e ricompense usa la scheda Staking."),10,Muted),0,1); StyleOutput(validators); stLayout.Controls.Add(validators,0,2); stake.Controls.Add(stLayout);
        var securityLayout=new TableLayoutPanel{Dock=DockStyle.Fill,Padding=new Padding(16),ColumnCount=1,RowCount=5};
        securityLayout.RowStyles.Add(new RowStyle(SizeType.Absolute,75));securityLayout.RowStyles.Add(new RowStyle(SizeType.Absolute,45));securityLayout.RowStyles.Add(new RowStyle(SizeType.Absolute,45));securityLayout.RowStyles.Add(new RowStyle(SizeType.Percent,100));
        securityLayout.Controls.Add(L(UiLang.T("La seed ripristina le chiavi. La password protegge il keyring locale. Conserva la seed offline. Nessuna passphrase BIP39 opzionale in questa versione."),10,Fg),0,0);
        securityLayout.Controls.Add(B(UiLang.T("Recupera wallet da seed"),delegate{RecoverWallet();}),0,1);
        var choose=B(UiLang.T("Seleziona wallet esistente"),delegate{SelectWallet();}); choose.Dock=DockStyle.Top; choose.Height=42; securityLayout.Controls.Add(choose,0,2);
        var renew=B(UiLang.Pick("Rinnova Identity","Renew Identity","Renovar Identity"),delegate{_=PrepareIdentityRenewalAsync();}); renew.Dock=DockStyle.Top; renew.Height=42; securityLayout.Controls.Add(renew,0,3);
        securityLayout.RowStyles[3].SizeType=SizeType.Absolute;
        securityLayout.RowStyles[3].Height=45;
        securityLayout.RowStyles.Add(new RowStyle(SizeType.Percent,100));
        var activate=B(UiLang.Pick("Attiva Chat","Activate Chat","Activar Chat"),
            delegate{_=PrepareFirstIdentityAsync();});
        activate.Dock=DockStyle.Top;
        activate.Height=42;
        securityLayout.Controls.Add(activate,0,4);
        walletTab.Controls.Add(securityLayout);
        BuildNodeTab(nodeTab); BuildDashboard(home,tabs,send,staking,history,chatTab); BuildModernShell(root,tabs); status.Text=UiLang.T("RPC locale 127.0.0.1:45657 • Controllo avvio Full Node WAN..."); status.ForeColor=Muted; status.Dock=DockStyle.Fill; status.TextAlign=ContentAlignment.MiddleLeft; status.AutoEllipsis=true; root.Controls.Add(status,0,4);
        address.TextChanged+=delegate { balanceEpoch++; balance.Text="— AUR"; lastAutoAttempt=DateTime.MinValue; balanceNote=UiLang.T("in attesa"); UpdateBalanceCaption(); ResetHistoryAddress(); ResetStakingAddress(); ResetDashboard(); if(chatPaymentHash!=null){chatPaymentHash.Clear();chatPaymentStatus.Text=UiLang.T("Pagamenti TESTNET: scegli un contatto verificato online. Ricevuta locale.");} }; LoadProfile();
        Shown+=async delegate {
            // Start an existing secure node once on launch; never initialize a new identity automatically.
            if(Directory.Exists(nodeHome)) {
                bool verified=false;
                nodeOperation=true; UpdateNodeButtons();
                try {
                    await Task.Run(()=>{ VerifySha(cli,BinarySha); RequireExistingNodeFiles(); LoadNodeIdentity(); VerifySecureNodeConfig(); });
                    verified=true;
                }
                catch(Exception ex) { NodeId=""; startupError=UiLang.T("Verifica nodo esistente: ")+ex.Message; }
                finally { nodeOperation=false; if(!closing)UpdateNodeButtons(); }
                if(closing)return;
                if(verified) {
                    try {
                        // Existing processes are not adopted for shutdown. Never start a duplicate,
                        // even when the old process is not yet listening on RPC.
                        var existing=Process.GetProcessesByName(Path.GetFileNameWithoutExtension(cli));
                        bool running;
                        try { running=existing.Length>0; } finally { foreach(var p in existing)p.Dispose(); }
                        if(!running && !PortUsed(45656) && !PortUsed(45657) && !PortUsed(59093))
                            await StartNodeAsync(false);
                    } catch(Exception ex) { startupError=UiLang.T("Avvio automatico nodo: ")+ex.Message; }
                }
            } else {
                startupError="SYNC-011: home migrata assente; nessuna inizializzazione consentita.";
            }
            if(closing)return;
            nodeTimer.Start();
            await PollNodeAsync();
        };
        FormClosing+=delegate(object sender,FormClosingEventArgs e) {
            if(e.CloseReason==CloseReason.UserClosing && (busy||nodeOperation||ChatStarting)) { e.Cancel=true; MessageBox.Show(this,UiLang.T("Attendi la fine dell'operazione.")); return; }
            if(e.CloseReason==CloseReason.UserClosing && IsOwnedRunning()) { e.Cancel=true; MessageBox.Show(this,UiLang.Pick("Ferma il nodo Secure Multi-Peer dalla scheda Full Node prima di chiudere.","Stop the Secure Multi-Peer node from Full Node before closing.","Deten el nodo Secure Multi-Peer desde Full Node antes de cerrar.")); return; }
            if(ownedChatPid>0) {
                try { StopOwnedRenewalChat(); }
                catch(Exception ex) {
                    if(e.CloseReason==CloseReason.UserClosing) {
                        e.Cancel=true;
                        MessageBox.Show(this,ex.Message);
                        return;
                    }
                }
            }
            closing=true; nodeTimer.Stop(); DisposeHistoryNotifications();
        };
    }
    private void BuildNodeTab(TabPage tab) {
        var layout=new TableLayoutPanel { Dock=DockStyle.Fill, Padding=new Padding(16), ColumnCount=1, RowCount=4, BackColor=PanelBg };
        layout.RowStyles.Add(new RowStyle(SizeType.Absolute,36)); layout.RowStyles.Add(new RowStyle(SizeType.Absolute,44)); layout.RowStyles.Add(new RowStyle(SizeType.Percent,100)); layout.RowStyles.Add(new RowStyle(SizeType.Absolute,40));
        nodeSummary.Dock=DockStyle.Fill; nodeSummary.ForeColor=Gold; nodeSummary.Text=UiLang.T("Full Node WAN: controllo in corso..."); nodeSummary.TextAlign=ContentAlignment.MiddleLeft; nodeSummary.AutoEllipsis=true; layout.Controls.Add(nodeSummary,0,0);
        var buttons=new TableLayoutPanel { Dock=DockStyle.Fill, ColumnCount=4, RowCount=1 };
        for(int i=0;i<4;i++) buttons.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,25f));
        startNode=B(UiLang.T("Avvia nodo"),async delegate { try { await StartNodeAsync(); } catch(Exception ex) { Error(ex); } await PollNodeAsync(); });
        stopNode=B(UiLang.T("Ferma nodo"),async delegate { try { await StopNodeAsync(); } catch(Exception ex) { Error(ex); } await PollNodeAsync(); });
        pollNode=B(UiLang.T("Aggiorna stato"),async delegate { await PollNodeAsync(); });
        actions.Remove(startNode); actions.Remove(stopNode); actions.Remove(pollNode);
        var peerManager=B("Peer Manager",delegate { ShowSecurePeerManager(); });
        buttons.Controls.Add(startNode,0,0); buttons.Controls.Add(stopNode,1,0); buttons.Controls.Add(pollNode,2,0); buttons.Controls.Add(peerManager,3,0); layout.Controls.Add(buttons,0,1);
        StyleOutput(nodeDetails); layout.Controls.Add(nodeDetails,0,2);
        layout.Controls.Add(L(UiLang.T("Nodo avviato da questa app: arresto controllato. Nodo esterno: usa Ctrl+C nella sua console. Nessuna chiave viene modificata."),9,Muted),0,3);
        tab.Controls.Add(layout); nodeTimer.Interval=4000; nodeTimer.Tick+=async delegate { await PollNodeAsync(); }; UpdateNodeButtons();
    }
    private bool IsOwnedRunning() { try { return ownedNode!=null && !ownedNode.HasExited; } catch { return false; } }
    private void UpdateNodeButtons() {
        if(startNode==null||stopNode==null||pollNode==null)return;
        foreach(var b in actions)b.Enabled=!busy&&!nodeOperation;
        startNode.Enabled=!busy&&!nodeOperation&&!polling&&!IsOwnedRunning()&&!endpointResponds&&!blockedPort;
        stopNode.Enabled=!busy&&!nodeOperation&&IsOwnedRunning();
        pollNode.Enabled=!polling&&!nodeOperation;
        if(refreshButton!=null)refreshButton.Enabled=!busy&&!nodeOperation&&!balanceRefreshRunning;
    }
    private static bool PortUsed(int port) {
        foreach(var ep in IPGlobalProperties.GetIPGlobalProperties().GetActiveTcpListeners()) if(ep.Port==port)return true;
        return false;
    }
    private static bool TryBlockTime(string text,out DateTimeOffset last) {
        return DateTimeOffset.TryParse(Regex.Replace(text,@"(\.\d{7})\d+","$1"),CultureInfo.InvariantCulture,DateTimeStyles.AssumeUniversal,out last);
    }
    private void RequireNodeIdentity(Dictionary<string,object> r) {
        var n=D(r,"node_info");
        if(NodeId.Length!=40||S(n,"network")!=Chain||S(n,"id")!=NodeId||S(n,"moniker")!=nodeMoniker||S(D(r,"validator_info"),"voting_power")!="0")throw new Exception(UiLang.T("RPC non corrisponde ad Full Node WAN: operazione annullata."));
    }
    private static void VerifySha(string path,string expected) {
        using(var sha=SHA256.Create())using(var f=File.OpenRead(path)) {
            if(!String.Equals(BitConverter.ToString(sha.ComputeHash(f)).Replace("-",""),expected,StringComparison.OrdinalIgnoreCase))throw new Exception(UiLang.T("SHA256 non corrispondente: ")+Path.GetFileName(path));
        }
    }
    private static void SetToml(string path,string section,string key,string value) {
        string[] lines=File.ReadAllLines(path); string current=""; int found=0;
        for(int i=0;i<lines.Length;i++) {
            var m=Regex.Match(lines[i],@"^\s*\[([^\]]+)\]"); if(m.Success)current=m.Groups[1].Value;
            if(current==section && Regex.IsMatch(lines[i],@"^\s*"+Regex.Escape(key)+@"\s*=")) {lines[i]=key+" = "+value;found++;}
        }
        if(found!=1)throw new Exception(UiLang.T("Configurazione non riconosciuta: ")+section+" / "+key);
        File.WriteAllLines(path,lines,new UTF8Encoding(false));
    }
    private string ReadNodeId(string home) {
        string id=RunCli("comet show-node-id --home \""+home+"\"").Trim();
        if(!Regex.IsMatch(id,@"^[a-f0-9]{40}$"))throw new Exception(UiLang.T("Identita P2P non valida."));
        return id;
    }
    private void LoadNodeIdentity() {
        VerifySha(Path.Combine(nodeHome,"config","genesis.json"),GenesisSha);
        NodeId=ReadNodeId(nodeHome); nodeMoniker="AW-"+NodeId.Substring(0,8);
    }
    private void InitializeWanNode() {
        string genesis=Path.Combine(AppDomain.CurrentDomain.BaseDirectory,"genesis.json"); VerifySha(genesis,GenesisSha);
        Directory.CreateDirectory(Path.GetDirectoryName(nodeHome));
        string temp=nodeHome+".initializing-"+Guid.NewGuid().ToString("N");
        // Never replace a pre-existing node, and never import a node key from a release.
        try {
            RunCli("init AW-WAN --chain-id "+Chain+" --home \""+temp+"\"");
            string id=ReadNodeId(temp); string cfg=Path.Combine(temp,"config","config.toml"), app=Path.Combine(temp,"config","app.toml");
            var manual=SecureWalletPeerPolicy.ValidateManual(pendingSecurePeers,id);
            File.Copy(genesis,Path.Combine(temp,"config","genesis.json"),true);
            foreach(var kv in SecureWalletPeerPolicy.Root("AW-"+id.Substring(0,8)))SetToml(cfg,"",kv.Key,kv.Value);
            foreach(var kv in SecureWalletPeerPolicy.Rpc())SetToml(cfg,"rpc",kv.Key,kv.Value);
            foreach(var kv in SecureWalletPeerPolicy.P2p(manual))SetToml(cfg,"p2p",kv.Key,kv.Value);
            SetToml(cfg,"statesync","enable","false");
            SetToml(cfg,"instrumentation","prometheus","false");
            SetToml(app,"","minimum-gas-prices","\"0.01uaur\"");
            SetToml(app,"grpc","address","\"127.0.0.1:59093\"");
            SetToml(app,"api","enable","false");
            VerifySha(Path.Combine(temp,"config","genesis.json"),GenesisSha);
            SecureWalletPeerPolicy.VerifyConfig(File.ReadAllLines(cfg),File.ReadAllLines(app),"AW-"+id.Substring(0,8),id);
            Directory.Move(temp,nodeHome);
        } catch(Exception ex) { throw new Exception(UiLang.T("Inizializzazione WAN non completata. Il vecchio nodo non e stato modificato. Cartella di lavoro: ")+temp+"\r\n"+ex.Message); }
    }
    private List<string> VerifySecureNodeConfig() {
        if(!Regex.IsMatch(NodeId,@"^[a-f0-9]{40}$"))throw new Exception("Identita Secure Multi-Peer non verificata.");
        RequireExistingNodeFiles();
        VerifySha(Path.Combine(nodeHome,"config","genesis.json"),GenesisSha);
        return SecureWalletPeerPolicy.VerifyConfig(
            File.ReadAllLines(Path.Combine(nodeHome,"config","config.toml")),
            File.ReadAllLines(Path.Combine(nodeHome,"config","app.toml")),nodeMoniker,NodeId);
    }
    // Verify the exact existing wallet policy on a staged, stopped copy before publication.
    // The migration script separately proves the node ID and byte-for-byte data copy.
    internal static int VerifySync011Staging(string staging,string id) {
        try {
            if(!Regex.IsMatch(id,@"^[a-f0-9]{40}$"))return 41;
            string parent=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),"AurumDesktopTestnet2");
            string full=Path.GetFullPath(staging);
            if(!String.Equals(Path.GetDirectoryName(full),parent,StringComparison.OrdinalIgnoreCase)||
               !Regex.IsMatch(Path.GetFileName(full),@"^wan-node-secure-v068-sync011\.staging-[a-f0-9]{32}$"))return 42;
            foreach(string dir in new[]{parent,full,Path.Combine(full,"config"),Path.Combine(full,"data")})
                if(!Directory.Exists(dir)||(File.GetAttributes(dir)&FileAttributes.ReparsePoint)!=0)return 43;
            foreach(string f in new[]{"config/config.toml","config/app.toml","config/genesis.json","config/node_key.json","config/priv_validator_key.json","data/priv_validator_state.json"})
                if(!File.Exists(Path.Combine(full,f))||(File.GetAttributes(Path.Combine(full,f))&FileAttributes.ReparsePoint)!=0)return 43;
            VerifySha(Path.Combine(AppDomain.CurrentDomain.BaseDirectory,"aurumd-testnet2-windows-amd64.exe"),BinarySha);
            VerifySha(Path.Combine(full,"config","genesis.json"),GenesisSha);
            SecureWalletPeerPolicy.VerifyConfig(File.ReadAllLines(Path.Combine(full,"config","config.toml")),
                File.ReadAllLines(Path.Combine(full,"config","app.toml")),"AW-"+id.Substring(0,8),id);
            return 0;
        }catch{return 44;}
    }
    private void RequireExistingNodeFiles() {
        foreach(string dir in new[]{nodeHome,Path.Combine(nodeHome,"config"),Path.Combine(nodeHome,"data")}) {
            if(!Directory.Exists(dir)||(File.GetAttributes(dir)&FileAttributes.ReparsePoint)!=0)
                throw new Exception("Cartella nodo mancante o collegamento non ammesso.");
        }
        string book=Path.Combine(nodeHome,"config","addrbook.json");
        if(File.Exists(book)&&(File.GetAttributes(book)&FileAttributes.ReparsePoint)!=0)throw new Exception("Address book: collegamento non ammesso.");
        foreach(string file in new[]{"config/config.toml","config/app.toml","config/genesis.json","config/node_key.json","config/priv_validator_key.json","data/priv_validator_state.json"}) {
            var path=Path.Combine(nodeHome,file);
            if(!File.Exists(path)||(File.GetAttributes(path)&FileAttributes.ReparsePoint)!=0)
                throw new Exception(UiLang.T("File nodo mancante: ")+file+UiLang.T(". Nessuna rigenerazione automatica."));
        }
    }
    private async Task StartNodeAsync(bool allowInitialize=true) {
        if(busy||nodeOperation||closing||polling||IsOwnedRunning())return;
        if(!Directory.Exists(nodeHome))throw new Exception("SYNC-011: home migrata assente. Nessuna inizializzazione consentita.");
        balanceEpoch++; nodeEpoch++; nodeOnline=false; liveNode=UiLang.T("Nodo in avvio"); balanceNote=UiLang.T("in attesa"); balance.Text="— AUR"; lastAutoAttempt=DateTime.MinValue; UpdateBalanceCaption();
        nodeOperation=true; UpdateNodeButtons();
        try {
            // Bootstrap transport uses the three reviewed public numeric endpoints.
            // DNS failure may prevent wallet authorization, not isolated block sync.
            if(PortUsed(45657))throw new Exception("RPC gia occupato. Ferma il nodo esterno dal proprio wallet; nessuna adozione automatica.");
            nodeSummary.Text=UiLang.T("Verifica file e porte...");
            await Task.Run(()=> {
                if(PortUsed(45656)||PortUsed(45657)||PortUsed(59093))throw new Exception(UiLang.T("Porta P2P, RPC o gRPC occupata. Ferma prima il vecchio nodo."));
                VerifySha(cli,BinarySha);
                if(new DriveInfo(Path.GetPathRoot(nodeHome)).AvailableFreeSpace<4L*1024*1024*1024)throw new Exception(UiLang.T("Meno di 4 GiB liberi: avvio bloccato."));
                var existing=Process.GetProcessesByName(Path.GetFileNameWithoutExtension(cli));
                try { if(existing.Length>0)throw new Exception(UiLang.T("Ferma prima il vecchio nodo AURUM.")); } finally { foreach(var p in existing)p.Dispose(); }
                if(!Directory.Exists(nodeHome))throw new Exception("SYNC-011: home migrata assente. Nessuna inizializzazione consentita.");
                RequireExistingNodeFiles();
                LoadNodeIdentity();
                VerifySecureNodeConfig();
                if(!File.Exists(cli)||!File.Exists(Path.Combine(nodeHome,"config","config.toml"))||!File.Exists(Path.Combine(nodeHome,"config","app.toml"))||!File.Exists(Path.Combine(nodeHome,"config","node_key.json"))||!File.Exists(Path.Combine(nodeHome,"config","priv_validator_key.json"))||!File.Exists(Path.Combine(nodeHome,"data","priv_validator_state.json")))throw new Exception(UiLang.T("Binario o configurazione Full Node WAN mancante. Nessuna inizializzazione automatica."));
                using(var sha=SHA256.Create())using(var f=File.OpenRead(Path.Combine(nodeHome,"config","genesis.json"))) if(!String.Equals(BitConverter.ToString(sha.ComputeHash(f)).Replace("-",""),GenesisSha,StringComparison.OrdinalIgnoreCase))throw new Exception(UiLang.T("Genesis hash non corrispondente."));
                var processes=Process.GetProcessesByName(Path.GetFileNameWithoutExtension(cli));
                try { if(processes.Length>0)throw new Exception(UiLang.T("Un processo aurumd e' gia presente. Verifica prima di avviare un altro nodo.")); } finally { foreach(var proc in processes)proc.Dispose(); }
                if(PortUsed(45656)||PortUsed(45657)||PortUsed(59093))throw new Exception(UiLang.T("Porta P2P, RPC o gRPC occupata."));
                if(new DriveInfo(Path.GetPathRoot(nodeHome)).AvailableFreeSpace<4L*1024*1024*1024)throw new Exception(UiLang.T("Meno di 4 GiB liberi: avvio bloccato."));
            });
            if(closing)return;
            VerifySecureNodeConfig();
            if(PortUsed(45656)||PortUsed(45657)||PortUsed(59093))throw new Exception(UiLang.T("Porta occupata durante il controllo."));
            if(ownedNode!=null)ownedNode.Dispose();
            startupError=""; ownedNode=NodeConsole.Start(cli,nodeHome);
            nodeSummary.Text=UiLang.T("Full Node WAN avviato: attesa RPC e sincronizzazione."); status.Text=nodeSummary.Text;
        } finally { nodeOperation=false; UpdateNodeButtons(); }
    }
    private async Task StopNodeAsync() {
        if(busy||nodeOperation||!IsOwnedRunning())return;
        if(MessageBox.Show(this,UiLang.T("Arrestare Full Node WAN? I dati saranno conservati."),UiLang.T("Ferma nodo"),MessageBoxButtons.OKCancel)!=DialogResult.OK)return;
        balanceEpoch++; nodeEpoch++; nodeOnline=false; liveNode=UiLang.T("Nodo in arresto"); balanceNote=UiLang.T("non verificato"); balance.Text="— AUR"; lastAutoAttempt=DateTime.MinValue; UpdateBalanceCaption();
        nodeOperation=true; UpdateNodeButtons();
        try {
            var proc=ownedNode; nodeSummary.Text=UiLang.T("Arresto controllato in corso...");
            await Task.Run(()=> {
                if(proc.HasExited)return;
                var si=new ProcessStartInfo(Application.ExecutablePath,"--signal-owned-node "+proc.Id.ToString(CultureInfo.InvariantCulture)) { UseShellExecute=false,CreateNoWindow=true };
                using(var helper=Process.Start(si)) { if(helper==null||!helper.WaitForExit(5000)||helper.ExitCode!=0)throw new Exception(UiLang.T("Segnale non confermato. Usa Ctrl+C nella console Full Node WAN; nessun arresto forzato.")); }
                if(!proc.WaitForExit(20000))throw new Exception(UiLang.T("Il nodo sta ancora terminando. Attendi o controlla la sua console; nessun arresto forzato."));
            });
            nodeSummary.Text=UiLang.T("Full Node WAN arrestato. Database conservato."); status.Text=nodeSummary.Text; balance.Text="— AUR"; lastAutoAttempt=DateTime.MinValue;
        } finally { nodeOperation=false; UpdateNodeButtons(); }
    }
    private async Task PollNodeAsync() {
        if(polling||closing||nodeOperation)return;
        polling=true; UpdateNodeButtons();
        try {
            bool owned=IsOwnedRunning();
            if(!owned && ownedNode!=null)try { if(ownedNode.HasExited && ownedNode.ExitCode!=0) startupError=UiLang.T("Full Node WAN terminato con codice ")+ownedNode.ExitCode+UiLang.T(". Avvia manualmente per leggere il log."); }catch{}
            long ram=0; if(owned)try { ownedNode.Refresh(); ram=ownedNode.WorkingSet64; }catch{}
            bool measure=(DateTime.UtcNow-storageMeasured).TotalSeconds>30;
            long nodePollEpoch=nodeEpoch;
            var snapshot=await Task.Run(()=> {
                var snap=new NodeSnapshot();
                if(measure) {
                    try { long bytes=0; foreach(var f in Directory.EnumerateFiles(Path.Combine(nodeHome,"data"),"*",SearchOption.AllDirectories)) { try { bytes+=new FileInfo(f).Length; } catch(IOException){} }
                        snap.Storage=String.Format(CultureInfo.InvariantCulture,UiLang.T("DB: {0:F1} MiB | Disco libero: {1:F2} GiB"),bytes/1048576d,new DriveInfo(Path.GetPathRoot(nodeHome)).AvailableFreeSpace/1073741824d);
                    } catch { snap.Storage=UiLang.T("Dimensione database non disponibile"); }
                }
                try { snap.Blocked=PortUsed(45657); if(!snap.Blocked) { snap.Summary=UiLang.T("RPC non attivo"); return snap; }
                    var r=Get("/status"); snap.Responds=true; RequireNodeIdentity(r); var sync=D(r,"sync_info");
                    var manual=VerifySecureNodeConfig();
                    var net=Get("/net_info"); var peers=S(net,"n_peers");
                    var peerLines=new StringBuilder(); bool publicConnected=false; IPAddress[] gatewayIps=null;
                    try{gatewayIps=RequirePublicGateway();}catch{peerLines.AppendLine("Pinned DNS non verificato: autorizzazione wallet bloccata.");}
                    var connected=net["peers"] as object[];
                    if(connected!=null)foreach(var item in connected) {
                        var pd=(Dictionary<string,object>)item;
                        bool trusted=owned&&IsTrustedGatewayPeer(pd,gatewayIps);if(trusted)publicConnected=true;
                        peerLines.AppendLine(DescribeSecurePeer(pd,manual,trusted));
                    }
                    int n; long height; DateTimeOffset last;
                    bool fresh=TryBlockTime(S(sync,"latest_block_time"),out last)&&SecureWalletPeerPolicy.Fresh(DateTimeOffset.UtcNow,last);
                    bool caught=String.Equals(S(sync,"catching_up"),"False",StringComparison.OrdinalIgnoreCase);
                    bool validHeight=Int64.TryParse(S(sync,"latest_block_height"),NumberStyles.None,CultureInfo.InvariantCulture,out height)&&height>0;
                    snap.Online=owned&&caught&&fresh&&validHeight&&publicConnected&&Int32.TryParse(peers,out n)&&n>0;
                    snap.Summary=snap.Online?UiLang.T("SINCRONIZZATO"):(!owned?"RPC ESTERNO / WALLET BLOCCATO":(!caught?UiLang.T("SINCRONIZZAZIONE IN CORSO"):(!publicConnected?"GATEWAY FIDATO ASSENTE / WALLET BLOCCATO":UiLang.T("RETE NON AGGIORNATA / PEER ASSENTI"))));
                    snap.Height=S(sync,"latest_block_height");
                    snap.Details="Chain: "+Chain+"\r\nP2P ID: "+NodeId+UiLang.T("\r\nUltimo blocco: ")+S(sync,"latest_block_height")+UiLang.T(" | Primo: ")+S(sync,"earliest_block_height")+UiLang.T("\r\nUltimo blocco UTC: ")+S(sync,"latest_block_time")+"\r\nPeer: "+peers+" | Voting power: "+S(D(r,"validator_info"),"voting_power")+"\r\nCatching up: "+S(sync,"catching_up")+UiLang.T("\r\nPeer WAN verificato: ")+publicConnected+"\r\nPEX: true | budget P2P: "+SecureWalletPeerPolicy.ConnectionBudget+" | target outbound: "+SecureWalletPeerPolicy.OutboundTarget(manual.Count)+" | inbound: 0\r\n"+peerLines.ToString();
                } catch(Exception ex) { snap.Online=false; snap.Summary=UiLang.T("RPC non verificato"); snap.Details=ex.Message; }
                return snap;
            });
            if(closing||IsDisposed||nodeOperation||nodePollEpoch!=nodeEpoch)return;
            endpointResponds=snapshot.Responds; blockedPort=snapshot.Blocked;
            if(snapshot.Online)startupError="";
            if(!snapshot.Responds && !String.IsNullOrEmpty(startupError)) snapshot.Details=startupError+"\r\n"+snapshot.Details;
            if(measure) { storageStatus=snapshot.Storage; storageMeasured=DateTime.UtcNow; }
            nodeSummary.Text="Full Node WAN | "+snapshot.Summary; nodeSummary.ForeColor=snapshot.Online?Color.LightGreen:Gold;
            nodeDetails.Text=snapshot.Details+"\r\nRPC: 127.0.0.1:45657 | Secure Multi-Peer | PEX\r\nHOME: "+nodeHome+"\r\n"+(owned?UiLang.T("Processo gestito | RAM: ")+(ram/1048576L)+" MiB":(snapshot.Responds?UiLang.T("Processo esterno: nessun arresto automatico"):UiLang.T("Nessun processo gestito")))+"\r\n"+storageStatus;
            bool wasOnline=nodeOnline;
            nodeOnline=snapshot.Online;
            liveNode=nodeOnline?UiLang.T("Online • blocco ")+snapshot.Height:snapshot.Summary;
            if(!nodeOnline) {
                balanceEpoch++; lastAutoAttempt=DateTime.MinValue;
                balanceNote=UiLang.T("non verificato"); balance.Text="— AUR";
                if(!busy && (wasOnline || status.Text.StartsWith(UiLang.T("RPC locale")) || status.Text.StartsWith("Full Node WAN") || status.Text.StartsWith("ONLINE")))
                    status.Text="Full Node WAN | "+snapshot.Summary+(String.IsNullOrEmpty(snapshot.Details)?"":UiLang.T(" | Vedi scheda Full Node"));
            } else if(!busy && !nodeOperation) {
                if(!wasOnline) { lastAutoAttempt=DateTime.MinValue; status.Text=UiLang.T("Full Node WAN sincronizzato • aggiornamento automatico attivo"); }
                var a=address.Text.Trim();
                if(IsAddress(a) && !balanceRefreshRunning && (DateTime.UtcNow-lastAutoAttempt).TotalSeconds>=BalanceRefreshSeconds) {
                    // Read-only work runs independently from the 4 s node timer.
                    // AutoBalanceAsync handles all errors and never writes a stale result.
                    _ = AutoBalanceAsync(a);
                } else if(!IsAddress(a)) { balanceNote=UiLang.T("inserisci un indirizzo"); }
            }
            UpdateBalanceCaption();
            _ = RefreshHistoryAsync(false);
            _ = RefreshStakingAsync(false);
            _ = RefreshEconomicsAsync(false);
            _ = RefreshDashboardAsync();
            _ = RefreshChatBadgeAsync();

        } catch(Exception ex) { if(!closing && !IsDisposed && !nodeOperation) { nodeSummary.Text=UiLang.T("Controllo nodo: ")+ex.Message; nodeOnline=false; balanceEpoch++; lastAutoAttempt=DateTime.MinValue; liveNode=UiLang.T("Nodo non verificato"); balanceNote=UiLang.T("non verificato"); balance.Text="— AUR"; UpdateBalanceCaption(); } }
        finally { polling=false; if(!closing){UpdateNodeButtons();UpdateShellStatus();} }
    }
    private sealed class NodeSnapshot { public string Summary="",Details="",Storage="",Height=""; public bool Blocked,Responds,Online; }

    private static Label L(string t,int size,Color color) { return new Label { Text=t, Dock=DockStyle.Fill, ForeColor=color, Font=new Font("Segoe UI",size), TextAlign=ContentAlignment.MiddleLeft, AutoEllipsis=true }; }
    private static TabPage Tab(string name) { return new TabPage(name) { BackColor=PanelBg, ForeColor=Fg, UseVisualStyleBackColor=false }; }
    private Button B(string text,Action click) { var b=new Button { Text=text,Dock=DockStyle.Fill,FlatStyle=FlatStyle.Flat,BackColor=Gold,ForeColor=Color.FromArgb(25,22,16),Font=new Font("Segoe UI",10,FontStyle.Bold),Margin=new Padding(4) }; b.FlatAppearance.BorderSize=0; b.Click+=delegate { try { click(); } catch(Exception ex) { Error(ex); } }; actions.Add(b); return b; }
    private sealed class SecretPasteTextBox : TextBox { protected override bool ProcessCmdKey(ref Message msg,Keys keyData) { if(keyData==(Keys.Control|Keys.C)||keyData==(Keys.Control|Keys.X)||keyData==(Keys.Control|Keys.Insert)||keyData==(Keys.Shift|Keys.Delete))return true; if(keyData==(Keys.Control|Keys.A)){SelectAll();return true;} return base.ProcessCmdKey(ref msg,keyData); } protected override void WndProc(ref Message m){if(m.Msg==0x0300||m.Msg==0x0301)return;base.WndProc(ref m);} } private static void StyleInput(TextBox t) { t.Dock=DockStyle.Fill; t.BackColor=Bg; t.ForeColor=Fg; t.BorderStyle=BorderStyle.FixedSingle; t.Margin=new Padding(4,7,4,4); if(!t.ShortcutsEnabled)return; bool secret=t is SecretPasteTextBox; var menu=new ContextMenuStrip(); var copy=new ToolStripMenuItem(UiLang.Pick("Copia","Copy","Copiar")); var paste=new ToolStripMenuItem(UiLang.Pick("Incolla","Paste","Pegar")); var all=new ToolStripMenuItem(UiLang.Pick("Seleziona tutto","Select all","Seleccionar todo")); if(!secret){menu.Items.Add(copy);copy.Click+=delegate{t.Copy();};} menu.Items.Add(paste);menu.Items.Add(all);paste.Click+=delegate{if(!t.ReadOnly)t.Paste();};all.Click+=delegate{t.SelectAll();};menu.Opening+=delegate{copy.Enabled=!secret&&t.SelectionLength>0;paste.Enabled=!t.ReadOnly&&t.Enabled;all.Enabled=t.TextLength>0;};t.ContextMenuStrip=menu;t.Disposed+=delegate{menu.Dispose();};t.KeyDown+=delegate(object sender,KeyEventArgs e){if(e.Control&&e.KeyCode==Keys.A){t.SelectAll();e.SuppressKeyPress=true;}}; }
    private static void StyleOutput(TextBox t) { StyleInput(t); t.Multiline=true; t.ReadOnly=true; t.ScrollBars=ScrollBars.Vertical; t.WordWrap=true; t.Font=new Font("Consolas",10); }
    private static bool IsAddress(string a) { return HasReceiveChecksum(a); }
    private static bool IsAddressFormat(string a) { return a != null && Regex.IsMatch(a, @"^aur1[023456789acdefghjklmnpqrstuvwxyz]{38}$",RegexOptions.CultureInvariant); }
    private string Address() { string a=address.Text.Trim(); if(!IsAddress(a)) throw new Exception(UiLang.T("Inserisci un indirizzo pubblico aur1 valido (formato account).")); return a; }
    private string Alias() { string a=alias.Text.Trim(); if(!Regex.IsMatch(a,@"^[a-zA-Z0-9][a-zA-Z0-9_-]{0,39}$")) throw new Exception(UiLang.T("Alias: usa 1–40 caratteri, lettere, numeri, - o _.")); return a; }
    private void Error(Exception ex) { status.Text=UiLang.T("Errore: ")+ex.Message; MessageBox.Show(this,ex.Message,"AURUM",MessageBoxButtons.OK,MessageBoxIcon.Warning); }
    private void SetBusy(bool value) { if(value)balanceEpoch++; busy=value; foreach(var b in actions)b.Enabled=!value; alias.Enabled=address.Enabled=destination.Enabled=amount.Enabled=hash.Enabled=!value; UpdateNodeButtons(); }
    private void LoadProfile() { try { if(File.Exists(profile)) { var p=Parse(File.ReadAllText(profile)); alias.Text=S(p,"alias"); address.Text=S(p,"address"); } } catch { status.Text=UiLang.T("Profilo locale non leggibile; inseriscilo di nuovo."); } }
    private void SaveProfile(bool notify) { var a=Address(); var n=Alias(); Directory.CreateDirectory(Path.GetDirectoryName(profile)); File.WriteAllText(profile,json.Serialize(new Dictionary<string,string>{{"alias",n},{"address",a}}),Encoding.UTF8); if(notify)status.Text=UiLang.T("Profilo pubblico salvato; nessuna password o chiave copiata."); }
    private void CopyAddress() { Clipboard.SetText(Address()); status.Text=UiLang.T("Indirizzo pubblico copiato."); }
    private Dictionary<string,object> Parse(string s) { var d=new JavaScriptSerializer { MaxJsonLength=8000000 }.DeserializeObject(s) as Dictionary<string,object>; if(d==null)throw new Exception(UiLang.T("Risposta JSON non valida.")); return d; }
    private static Dictionary<string,object> D(Dictionary<string,object> d,string key) { object v; if(!d.TryGetValue(key,out v)||!(v is Dictionary<string,object>))throw new Exception(UiLang.T("Campo RPC mancante: ")+key); return (Dictionary<string,object>)v; }
    private static string S(Dictionary<string,object> d,string key) { object v; return d.TryGetValue(key,out v)&&v!=null?Convert.ToString(v,CultureInfo.InvariantCulture):""; }
    private Dictionary<string,object> Get(string path) { var request=(HttpWebRequest)WebRequest.Create(Http+path); request.Proxy=null; request.Timeout=6000; request.ReadWriteTimeout=6000; request.AllowAutoRedirect=false; using(var response=request.GetResponse()) using(var reader=new StreamReader(response.GetResponseStream())) return D(Parse(reader.ReadToEnd()),"result"); }
    private string CheckNetwork() { if(!IsOwnedRunning())throw new Exception("Nodo Secure Multi-Peer non gestito: operazione bloccata."); VerifySecureNodeConfig(); var r=Get("/status"); RequireNodeIdentity(r); var sync=D(r,"sync_info"); if(!String.Equals(S(sync,"catching_up"),"False",StringComparison.OrdinalIgnoreCase))throw new Exception(UiLang.T("Il nodo non è sincronizzato.")); DateTimeOffset last;
        if(!TryBlockTime(S(sync,"latest_block_time"),out last)|| !SecureWalletPeerPolicy.Fresh(DateTimeOffset.UtcNow,last)) throw new Exception(UiLang.T("Ultimo blocco troppo vecchio: controlla la rete."));
        var gatewayIps=RequirePublicGateway(); var net=Get("/net_info"); bool valid=false; var list=net["peers"] as object[];
        if(list!=null)foreach(var item in list) {var peer=(Dictionary<string,object>)item; if(IsTrustedGatewayPeer(peer,gatewayIps))valid=true;}
        if(!valid)throw new Exception(UiLang.T("Peer gateway pubblico non connesso o non verificato."));
        long height;if(!Int64.TryParse(S(sync,"latest_block_height"),NumberStyles.None,CultureInfo.InvariantCulture,out height)||height<=0||!IsOwnedRunning())throw new Exception("Stato nodo non valido.");
        return S(sync,"latest_block_height"); }
    private string RunCli(string args) {
        if(!File.Exists(cli))throw new Exception(UiLang.T("CLI aurumd-testnet2-windows-amd64.exe mancante."));
        VerifySha(cli,BinarySha);
        var si=new ProcessStartInfo(cli,args) { WorkingDirectory=Path.GetDirectoryName(cli),UseShellExecute=false,CreateNoWindow=true,RedirectStandardOutput=true,RedirectStandardError=true };
        using(var p=Process.Start(si)) { var stdout=p.StandardOutput.ReadToEndAsync(); var stderr=p.StandardError.ReadToEndAsync(); if(!p.WaitForExit(18000)) { try{p.Kill();}catch{} throw new Exception(UiLang.T("Timeout CLI (18 s). Controlla Full Node WAN.")); } if(!Task.WaitAll(new Task[]{stdout,stderr},3000))throw new Exception(UiLang.T("Timeout lettura CLI.")); if(p.ExitCode!=0)throw new Exception("CLI: "+(stderr.Result.Trim().Length>0?stderr.Result.Trim():stdout.Result.Trim())); return stdout.Result; }
    }
    private decimal QueryBalance(string a) { var r=Parse(RunCli("query bank balance "+a+" uaur --node "+Rpc+" --output json")); object b; if(!r.TryGetValue("balance",out b))throw new Exception(UiLang.T("Saldo non presente nella risposta.")); if(b==null)return 0; var coin=D(r,"balance"); if(S(coin,"denom")!="uaur")throw new Exception(UiLang.T("Denominazione inattesa.")); decimal n=Decimal.Parse(S(coin,"amount"),NumberStyles.None,CultureInfo.InvariantCulture); if(n<0)throw new Exception(UiLang.T("Saldo non valido.")); return n; }
    private void UpdateBalanceCaption() {
        if(closing || IsDisposed || balanceCaption==null)return;
        balanceCaption.Text=UiLang.T("SALDO / AUR | ")+liveNode+" | "+(balanceRefreshRunning && nodeOnline?"lettura...":balanceNote);
        balanceCaption.ForeColor=nodeOnline?Muted:Gold;
    }
    private void ApplyBalance(decimal value) {
        balance.Text=Fmt(value)+" AUR";
        balanceNote=UiLang.T("saldo ")+DateTime.Now.ToString("HH:mm:ss",CultureInfo.InvariantCulture);
    }
    private async void RefreshBalance() {
        if(busy||nodeOperation||balanceRefreshRunning||closing)return;
        try {
            var a=Address(); SetBusy(true); long epoch=balanceEpoch;
            lastAutoAttempt=DateTime.UtcNow; status.Text=UiLang.T("Verifica rete e saldo...");
            var result=await Task.Run(()=> { var h=CheckNetwork(); return Tuple.Create(QueryBalance(a),h); });
            if(!closing && epoch==balanceEpoch && address.Text.Trim()==a) {
                ApplyBalance(result.Item1);
                status.Text="ONLINE • "+Chain+UiLang.T(" • Blocco ")+result.Item2+UiLang.T(" • Full Node WAN RPC locale");
            } else if(!closing) { balanceNote=UiLang.T("non verificato"); status.Text=UiLang.T("Stato rete cambiato: attendi il prossimo aggiornamento."); }
        } catch(Exception ex) { if(!closing) { balance.Text="— AUR"; balanceNote=UiLang.T("non verificato"); Error(ex); } }
        finally { if(!closing) { SetBusy(false); UpdateBalanceCaption(); } }
    }
    private async Task AutoBalanceAsync(string a) {
        if(busy||nodeOperation||closing||balanceRefreshRunning||!nodeOnline)return;
        balanceRefreshRunning=true; lastAutoAttempt=DateTime.UtcNow; long epoch=balanceEpoch;
        try {
            UpdateNodeButtons(); UpdateBalanceCaption();
            var result=await Task.Run(()=> { CheckNetwork(); return QueryBalance(a); });
            if(!closing && !busy && !nodeOperation && nodeOnline && epoch==balanceEpoch && address.Text.Trim()==a)
                ApplyBalance(result);
        } catch(Exception) {
            if(!closing && !busy && !nodeOperation && nodeOnline && epoch==balanceEpoch && address.Text.Trim()==a) {
                balance.Text="— AUR"; balanceNote=UiLang.T("lettura fallita, riprovo");
            }
        } finally {
            balanceRefreshRunning=false;
            if(!closing && !IsDisposed) { UpdateNodeButtons(); UpdateBalanceCaption(); }
        }
    }
    private static string Fmt(decimal u) { return (u/AurScale).ToString("N8",CultureInfo.GetCultureInfo("it-CH")); }
    // Secrets are sent only through the child process's anonymous stdin pipe.
    // Never expose stdout/stderr from secret operations in diagnostics or logs.
    private Dictionary<string,object> SecretCommand(string args, string input, string expectedField) {
        Directory.CreateDirectory(PublicAlphaKeyringHome);
        if(Regex.IsMatch(args,@"(?:^|\s)--(?:home|keyring-dir)(?:=|\s|$)"))
            throw new Exception("Unexpected keyring path override.");
        args+=" --home "+ChatArg(PublicAlphaKeyringHome)+
              " --keyring-dir "+ChatArg(PublicAlphaKeyringHome);

        if(!File.Exists(cli))throw new Exception(UiLang.T("Motore AURUM mancante."));
        VerifySha(cli,BinarySha);
        var si=new ProcessStartInfo(cli,args) { WorkingDirectory=Path.GetDirectoryName(cli),UseShellExecute=false,CreateNoWindow=true,RedirectStandardInput=true,RedirectStandardOutput=true,RedirectStandardError=true,StandardOutputEncoding=Encoding.UTF8,StandardErrorEncoding=Encoding.UTF8 };
        using(var p=Process.Start(si)) {
            if(p==null)throw new Exception(UiLang.T("Impossibile avviare il motore AURUM."));
            var stdout=p.StandardOutput.ReadToEndAsync(); var stderr=p.StandardError.ReadToEndAsync();
            try { if(!String.IsNullOrEmpty(input)) { byte[] secretBytes=Encoding.UTF8.GetBytes(input); try { p.StandardInput.BaseStream.Write(secretBytes,0,secretBytes.Length); p.StandardInput.BaseStream.Flush(); } finally { Array.Clear(secretBytes,0,secretBytes.Length); } } p.StandardInput.Close(); }
            catch(IOException) { try {p.StandardInput.Close();}catch{} }
            if(!p.WaitForExit(45000)) { try{p.Kill();}catch{} throw new Exception(UiLang.T("Timeout motore AURUM. Nessun tentativo automatico; controlla lo stato prima di ripetere.")); }
            if(!Task.WaitAll(new Task[]{stdout,stderr},5000))throw new Exception(UiLang.T("Risposta incompleta. Non ripetere automaticamente."));
            if(p.ExitCode!=0)throw new Exception(UiLang.T("Operazione non completata: verifica password, alias e stato del wallet. Nessun nuovo tentativo automatico."));
            if(expectedField=="__wallet_list") {
                // SDK emits a JSON array of public key records (or null for an empty list).
                foreach(string stream in new[]{stdout.Result,stderr.Result}) {
                    var trimmed=stream.Trim();if(trimmed=="null")return new Dictionary<string,object>{{"__wallet_list",new object[0]}};
                    try {var list=new JavaScriptSerializer{MaxJsonLength=8000000}.DeserializeObject(trimmed) as object[];if(list!=null)return new Dictionary<string,object>{{"__wallet_list",list}};}catch{}
                }
                throw new Exception(UiLang.T("Lista wallet non verificabile. Nessuna creazione o sovrascrittura autorizzata."));
            }
            foreach(string stream in new[]{stdout.Result,stderr.Result}) {
                foreach(string line in new[]{stream.Trim()}) {
                    try {var r=Parse(line); if(!String.IsNullOrEmpty(S(r,expectedField)))return r;}catch{}
                }
                foreach(string line in stream.Split(new[]{'\r','\n'},StringSplitOptions.RemoveEmptyEntries)) {
                    if(!line.TrimStart().StartsWith("{"))continue;
                    try {var r=Parse(line.Trim()); if(!String.IsNullOrEmpty(S(r,expectedField)))return r;}catch{}
                }
            }
            throw new Exception(UiLang.T("Risposta del motore non riconosciuta. Controlla lo stato prima di ripetere."));
        }
    }
    private string NewAlias() {
        using(var f=new Form{Text=UiLang.T("AURUM | Nome del wallet"),StartPosition=FormStartPosition.CenterParent,FormBorderStyle=FormBorderStyle.FixedDialog,MaximizeBox=false,MinimizeBox=false,ClientSize=new Size(480,170),BackColor=Bg,ForeColor=Fg,Font=Font}) {
            var layout=new TableLayoutPanel{Dock=DockStyle.Fill,Padding=new Padding(16),ColumnCount=1,RowCount=3};
            layout.RowStyles.Add(new RowStyle(SizeType.Absolute,48));layout.RowStyles.Add(new RowStyle(SizeType.Absolute,38));layout.RowStyles.Add(new RowStyle(SizeType.Percent,100));
            layout.Controls.Add(L(UiLang.T("Scegli un alias nuovo: 1-40 caratteri, lettere, numeri, - o _. Nessuna sovrascrittura."),10,Fg),0,0);
            var t=new TextBox{MaxLength=40};StyleInput(t);layout.Controls.Add(t,0,1);
            var ok=new Button{Text=UiLang.T("Continua"),Dock=DockStyle.Fill,BackColor=Gold,ForeColor=Color.Black};layout.Controls.Add(ok,0,2);f.AcceptButton=ok;string result=null;
            ok.Click+=delegate{string n=t.Text.Trim();if(!Regex.IsMatch(n,@"^[a-zA-Z0-9][a-zA-Z0-9_-]{0,39}$")){MessageBox.Show(f,UiLang.T("Alias non valido."));return;}result=n;f.DialogResult=DialogResult.OK;};f.Controls.Add(layout);return f.ShowDialog(this)==DialogResult.OK?result:null;
        }
    }
    private List<Dictionary<string,object>> ReadWalletList(string pass) {
        var r=SecretCommand("keys list --keyring-backend file --output json",pass+"\n"+pass+"\n"+pass+"\n","__wallet_list");
        var list=r["__wallet_list"] as object[];if(list==null)throw new Exception(UiLang.T("Lista wallet non valida."));
        var result=new List<Dictionary<string,object>>();foreach(var v in list){var d=v as Dictionary<string,object>;if(d==null||String.IsNullOrEmpty(S(d,"name")))throw new Exception(UiLang.T("Lista wallet incompleta."));result.Add(d);}return result;
    }
    private async void SelectWallet() {
        if(BlockChatWalletChange())return;
        if(busy||nodeOperation)return;SetBusy(true);string pass=null;
        try {
            pass=Password(false);if(pass==null)return;
            var wallets=await Task.Run(()=>ReadWalletList(pass));
            var names=new List<string>();foreach(var d in wallets){var n=S(d,"name");if(Regex.IsMatch(n,@"^[a-zA-Z0-9][a-zA-Z0-9_-]{0,39}$")&&IsAddress(S(d,"address")))names.Add(n);}
            if(names.Count==0){MessageBox.Show(this,UiLang.T("Nessun wallet selezionabile."));return;}
            names.Sort(StringComparer.OrdinalIgnoreCase);
            string selected=null;
            using(var f=new Form{Text=UiLang.T("AURUM | Seleziona wallet"),StartPosition=FormStartPosition.CenterParent,FormBorderStyle=FormBorderStyle.FixedDialog,MaximizeBox=false,MinimizeBox=false,ClientSize=new Size(500,170),BackColor=Bg,ForeColor=Fg,Font=Font}) {
                var layout=new TableLayoutPanel{Dock=DockStyle.Fill,Padding=new Padding(16),ColumnCount=1,RowCount=3};layout.RowStyles.Add(new RowStyle(SizeType.Absolute,40));layout.RowStyles.Add(new RowStyle(SizeType.Absolute,42));layout.RowStyles.Add(new RowStyle(SizeType.Percent,100));
                layout.Controls.Add(L(UiLang.T("Scegli un wallet gia presente nel keyring."),10,Fg),0,0);var combo=new ComboBox{Dock=DockStyle.Fill,DropDownStyle=ComboBoxStyle.DropDownList};combo.Items.AddRange(names.ToArray());combo.SelectedIndex=0;layout.Controls.Add(combo,0,1);
                var ok=new Button{Text=UiLang.T("Apri wallet"),Dock=DockStyle.Fill,BackColor=Gold,ForeColor=Color.Black};layout.Controls.Add(ok,0,2);f.AcceptButton=ok;ok.Click+=delegate{selected=combo.SelectedItem as string;f.DialogResult=DialogResult.OK;};f.Controls.Add(layout);if(f.ShowDialog(this)!=DialogResult.OK)return;
            }
            if(String.IsNullOrEmpty(selected))return;
            var check=await Task.Run(()=>SecretCommand("keys show "+selected+" --keyring-backend file --output json",pass+"\n","address"));var a=S(check,"address");if(!IsAddress(a))throw new Exception(UiLang.T("Indirizzo non valido."));alias.Text=selected;address.Text=a;SaveProfile(false);lastAutoAttempt=DateTime.MinValue;status.Text=UiLang.T("Wallet selezionato.");
        }catch(Exception ex){Error(ex);}finally{pass=null;SetBusy(false);}
    }
    private static string NormalizeSeed(string s) {return Regex.Replace(s.Trim(),@"\s+"," ").ToLowerInvariant();}
    private string Password(bool confirm) {
        using(var f=new Form {Text=UiLang.T("AURUM | Password locale"),StartPosition=FormStartPosition.CenterParent,FormBorderStyle=FormBorderStyle.FixedDialog,MaximizeBox=false,MinimizeBox=false,ClientSize=new Size(500,confirm?245:195),BackColor=Bg,ForeColor=Fg,Font=Font}) {
            var layout=new TableLayoutPanel {Dock=DockStyle.Fill,Padding=new Padding(16),ColumnCount=1,RowCount=confirm?5:4};
            layout.RowStyles.Add(new RowStyle(SizeType.Absolute,72)); layout.RowStyles.Add(new RowStyle(SizeType.Absolute,35));
            if(confirm)layout.RowStyles.Add(new RowStyle(SizeType.Absolute,35)); layout.RowStyles.Add(new RowStyle(SizeType.Percent,100)); layout.RowStyles.Add(new RowStyle(SizeType.Absolute,42));
            layout.Controls.Add(L(confirm?UiLang.T("Password del keyring locale (minimo 8 caratteri). Se esiste gia un wallet, usa la sua password. Altrimenti scegline una nuova."):UiLang.T("Sblocca il keyring locale per autorizzare l'operazione."),10,Fg),0,0);
            var p=new SecretPasteTextBox{UseSystemPasswordChar=true,MaxLength=72,ShortcutsEnabled=true}; StyleInput(p); layout.Controls.Add(p,0,1);
            var q=new SecretPasteTextBox{UseSystemPasswordChar=true,MaxLength=72,ShortcutsEnabled=true}; StyleInput(q); if(confirm)layout.Controls.Add(q,0,2);
            var error=L("",9,Color.Orange); layout.Controls.Add(error,0,confirm?3:2);
            var ok=new Button{Text=UiLang.T("Conferma"),Dock=DockStyle.Fill,BackColor=Gold,ForeColor=Color.Black}; layout.Controls.Add(ok,0,confirm?4:3); f.AcceptButton=ok;
            string result=null; ok.Click+=delegate {string s=p.Text; if(s.Length<8||Encoding.UTF8.GetByteCount(s)>72||s!=s.Trim()||s.IndexOfAny(new[]{'\r','\n','\0'})>=0) {error.Text=UiLang.T("Usa 8-72 byte, senza spazi ai bordi o ritorni a capo.");return;} if(confirm&&s!=q.Text){error.Text=UiLang.T("Le password non coincidono.");return;} result=s; f.DialogResult=DialogResult.OK;};
            f.Controls.Add(layout); var answer=f.ShowDialog(this); p.Clear();q.Clear(); return answer==DialogResult.OK?result:null;
        }
    }
    private bool SeedBackup(string seed) {
        var words=seed.Split(' '); if(words.Length!=24)throw new Exception(UiLang.T("Frase generata non riconosciuta: attese 24 parole."));
        using(var f=new Form {Text=UiLang.T("AURUM | Backup della seed"),StartPosition=FormStartPosition.CenterParent,FormBorderStyle=FormBorderStyle.FixedDialog,MaximizeBox=false,MinimizeBox=false,ClientSize=new Size(610,430),BackColor=Bg,ForeColor=Fg,Font=Font}) {
            var layout=new TableLayoutPanel{Dock=DockStyle.Fill,Padding=new Padding(16),ColumnCount=1,RowCount=5};
            foreach(int h in new[]{56,196,42,40,52})layout.RowStyles.Add(new RowStyle(SizeType.Absolute,h));
            layout.Controls.Add(L(UiLang.T("Scrivi le 24 parole su carta, nell'ordine indicato. Non fotografarle, non condividerle. La password locale non sostituisce la seed."),10,Fg),0,0);
            var grid=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=3,RowCount=8}; for(int i=0;i<3;i++)grid.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100f/3));
            for(int i=0;i<8;i++)grid.RowStyles.Add(new RowStyle(SizeType.Percent,12.5f));
            for(int i=0;i<24;i++)grid.Controls.Add(L((i+1).ToString("00")+"  "+words[i],11,Gold),i/8,i%8);
            layout.Controls.Add(grid,0,1);
            layout.Controls.Add(L(UiLang.T("Conferma scrivendo le parole n. 5 e n. 19, separate da uno spazio."),10,Fg),0,2);
            var verify=new TextBox{ShortcutsEnabled=false,Enabled=false}; StyleInput(verify);layout.Controls.Add(verify,0,3);
            var ok=new Button{Text=UiLang.T("Ho scritto la seed - verifica backup"),Dock=DockStyle.Fill,BackColor=Gold,ForeColor=Color.Black}; layout.Controls.Add(ok,0,4);
            ok.Click+=delegate{if(grid.Visible){grid.Visible=false;verify.Enabled=true;verify.Focus();ok.Text=UiLang.T("Conferma backup e crea wallet");return;}if(NormalizeSeed(verify.Text)==words[4]+" "+words[18])f.DialogResult=DialogResult.OK;else {MessageBox.Show(f,UiLang.T("Le parole non coincidono. Ricontrolla il backup."));grid.Visible=true;verify.Clear();verify.Enabled=false;ok.Text=UiLang.T("Ho scritto la seed - verifica backup");}};
            f.Controls.Add(layout);bool result=f.ShowDialog(this)==DialogResult.OK;verify.Clear();return result;
        }
    }
    private string RestoreSeed() {
        using(var f=new Form{Text=UiLang.T("AURUM | Recupera wallet"),StartPosition=FormStartPosition.CenterParent,FormBorderStyle=FormBorderStyle.FixedDialog,MaximizeBox=false,MinimizeBox=false,ClientSize=new Size(560,235),BackColor=Bg,ForeColor=Fg,Font=Font}) {
            var layout=new TableLayoutPanel{Dock=DockStyle.Fill,Padding=new Padding(16),ColumnCount=1,RowCount=3}; layout.RowStyles.Add(new RowStyle(SizeType.Absolute,70));layout.RowStyles.Add(new RowStyle(SizeType.Percent,100));layout.RowStyles.Add(new RowStyle(SizeType.Absolute,42));
            layout.Controls.Add(L(UiLang.T("Inserisci le 12 o 24 parole del wallet AURUM (derivazione predefinita, nessuna passphrase BIP39 aggiuntiva). Non usare seed di wallet reali."),10,Fg),0,0);
            var t=new SecretPasteTextBox{Multiline=true,ShortcutsEnabled=true,MaxLength=400};StyleInput(t);layout.Controls.Add(t,0,1);
            var ok=new Button{Text=UiLang.T("Continua"),Dock=DockStyle.Fill,BackColor=Gold,ForeColor=Color.Black};layout.Controls.Add(ok,0,2); string result=null;
            ok.Click+=delegate{var s=NormalizeSeed(t.Text);if(!Regex.IsMatch(s,@"^[a-z]+( [a-z]+){11}$|^[a-z]+( [a-z]+){23}$")){MessageBox.Show(f,UiLang.T("Inserisci 12 o 24 parole inglesi."));return;} result=s;f.DialogResult=DialogResult.OK;};f.Controls.Add(layout);var answer=f.ShowDialog(this);t.Clear();return answer==DialogResult.OK?result:null;
        }
    }
    private async void CreateWallet() { await ProvisionWallet(false); }
    private async void RecoverWallet() { await ProvisionWallet(true); }
    private async Task ProvisionWallet(bool recover) {
        if(BlockChatWalletChange())return;
        if(busy||nodeOperation)return; SetBusy(true); string pass=null,seed=null;
        try {
            if(MessageBox.Show(this,UiLang.T("Verrà aggiunto un nuovo alias locale senza sostituire il wallet esistente. Solo monete TESTNET."),recover?UiLang.T("Recupera wallet"):UiLang.T("Nuovo wallet"),MessageBoxButtons.OKCancel)!=DialogResult.OK)return;
            string n=NewAlias();if(n==null)return;string expected="";
            pass=Password(true);if(pass==null)return;
            var prior=await Task.Run(()=>ReadWalletList(pass));
            foreach(var item in prior)if(String.Equals(S(item,"name"),n,StringComparison.OrdinalIgnoreCase))throw new Exception(UiLang.T("Alias gia esistente. Scegline un altro; nessuna chiave modificata."));
            if(recover) {seed=RestoreSeed();if(seed==null)return;var derived=await Task.Run(()=>SecretCommand("keys add "+n+" --recover --dry-run --keyring-backend memory --output json",seed+"\n","address"));expected=S(derived,"address");derived.Clear();if(!IsAddress(expected))throw new Exception(UiLang.T("Indirizzo non valido."));}
            else {
                status.Text=UiLang.T("Generazione locale della seed...");
                var generated=await Task.Run(()=>SecretCommand("keys add "+n+" --dry-run --keyring-backend memory --output json","","mnemonic"));
                seed=NormalizeSeed(S(generated,"mnemonic"));expected=S(generated,"address"); if(!IsAddress(expected))throw new Exception(UiLang.T("Indirizzo generato non valido."));
                generated.Clear(); if(!SeedBackup(seed))return;
            }
            var current=await Task.Run(()=>ReadWalletList(pass));
            foreach(var item in current)if(String.Equals(S(item,"name"),n,StringComparison.OrdinalIgnoreCase))throw new Exception(UiLang.T("Alias gia esistente. Nessuna chiave modificata."));if(recover){foreach(var item in current)if(String.Equals(S(item,"address"),expected,StringComparison.Ordinal))throw new Exception(UiLang.Pick("Wallet gia presente. Usa Seleziona wallet esistente.","Wallet already exists. Use Select existing wallet.","La cartera ya existe. Usa Seleccionar cartera existente."));}
            status.Text=UiLang.T("Salvataggio cifrato nel keyring locale...");
            var r=await Task.Run(()=>SecretCommand("keys add "+n+" --recover --keyring-backend file --output json",seed+"\n"+pass+"\n"+pass+"\n","address"));
            string a=S(r,"address"); if(!IsAddress(a)||(expected!=""&&a!=expected))throw new Exception(UiLang.T("Indirizzo non corrispondente. Non finanziare il wallet."));
            var check=await Task.Run(()=>SecretCommand("keys show "+n+" --keyring-backend file --output json",pass+"\n","address"));
            if(S(check,"address")!=a)throw new Exception(UiLang.T("Verifica keyring fallita. Non finanziare il wallet."));
            alias.Text=n;address.Text=a;SaveProfile(false);status.Text=UiLang.T("Wallet locale verificato: ")+a; lastAutoAttempt=DateTime.MinValue;
        }catch(Exception ex){Error(ex);}finally{pass=null;seed=null;SetBusy(false);}
    }
    private async void ShowAddress() {
        if(BlockChatWalletChange())return;
        if(busy||nodeOperation)return;string pass=null;SetBusy(true);
        try {var n=Alias();pass=Password(false);if(pass==null)return;var r=await Task.Run(()=>SecretCommand("keys show "+n+" --keyring-backend file --output json",pass+"\n","address")); var a=S(r,"address");if(!IsAddress(a))throw new Exception(UiLang.T("Indirizzo non valido."));address.Text=a;SaveProfile(false);status.Text=UiLang.T("Indirizzo verificato dal keyring locale.");}catch(Exception ex){Error(ex);}finally{pass=null;SetBusy(false);}
    }
    private async void Send() { await SendCoreAsync(); }
    // Both native entry points use the same confirmation, network and keyring checks.
    private async Task SendCoreAsync(string selectedRecipient=null,string selectedAmount=null,string expectedSender=null,Action<string,int> onSubmitted=null) {
        if(busy||nodeOperation||closing)return; string pass=null;SetBusy(true);bool broadcastStarted=false;
        try {
            var sender=Address();var dest=selectedRecipient??destination.Text.Trim();if(!IsAddress(dest)||sender==dest)throw new Exception(UiLang.T("Destinatario non valido."));
            if(expectedSender!=null&&(sender!=expectedSender||!HasReceiveChecksum(sender)||!HasReceiveChecksum(dest)))throw new Exception(UiLang.T("Identita wallet/Chat non corrispondente o checksum non valido."));
            var input=(selectedAmount??amount.Text).Trim().Replace(',','.');if(!Regex.IsMatch(input,@"^[0-9]+(\.[0-9]{1,8})?$"))throw new Exception(UiLang.T("Importo: massimo 8 decimali."));
            decimal value=Decimal.Parse(input,CultureInfo.InvariantCulture)*AurScale;if(value<=0||value>1000000m*AurScale)throw new Exception(UiLang.T("Importo fuori intervallo."));
            var n=Alias(); status.Text=UiLang.T("Controllo rete e fondi...");decimal available=await Task.Run(()=>{CheckNetwork();return QueryBalance(sender);});if(nodeOnline){ApplyBalance(available);UpdateBalanceCaption();}
            if(available<value+Fee)throw new Exception(UiLang.T("Saldo insufficiente."));
            if(MessageBox.Show(this,UiLang.T("Mittente: ")+sender+UiLang.T("\nDestinatario: ")+dest+UiLang.T("\nImporto: ")+Fmt(value)+UiLang.T(" AUR\nFee: ")+Fmt(Fee)+UiLang.T(" AUR\n\nAutorizzare invio TESTNET?"),UiLang.T("Conferma transazione"),MessageBoxButtons.OKCancel,MessageBoxIcon.Question)!=DialogResult.OK)return;
            pass=Password(false);if(pass==null)return;
            var k=await Task.Run(()=>SecretCommand("keys show "+n+" --keyring-backend file --output json",pass+"\n","address"));if(S(k,"address")!=sender)throw new Exception(UiLang.T("Alias e indirizzo non corrispondono: invio annullato."));
            string args="tx bank send "+sender+" "+dest+" "+value.ToString("0",CultureInfo.InvariantCulture)+"uaur --chain-id "+Chain+" --node "+Rpc+" --keyring-backend file --gas 200000 --fees 10000uaur --broadcast-mode sync --output json --yes";
            status.Text=UiLang.T("Firma locale e trasmissione...");broadcastStarted=true;
            var r=await Task.Run(()=>{CheckNetwork();return SecretCommand(args,pass+"\n","txhash");});
            string h=S(r,"txhash");int code;if(!Regex.IsMatch(h,@"^[A-Fa-f0-9]{64}$")||!Int32.TryParse(S(r,"code"),out code))throw new Exception(UiLang.T("Risposta invio incompleta."));
            hash.Text=h.ToUpperInvariant();receipt.Text="Txhash: "+h+"\r\nCode: "+code+"\r\n"+(code==0?UiLang.T("Accettata dal mempool; verifica on-chain necessaria."):UiLang.T("Rifiutata dal nodo; verifica prima di ripetere."));
            status.Text=code==0?UiLang.T("Inviata: verifica on-chain nella scheda transazione."):UiLang.T("Nodo ha rifiutato l'invio.");lastAutoAttempt=DateTime.MinValue; if(nodeOnline){balanceNote=UiLang.T("saldo da aggiornare");UpdateBalanceCaption();}
            if(onSubmitted!=null)onSubmitted(h.ToUpperInvariant(),code);
        }catch(Exception ex){Error(broadcastStarted?new Exception(UiLang.T("Esito invio da verificare. Non ripetere alla cieca. ")+ex.Message):ex);}finally{pass=null;SetBusy(false);}
    }
    private async void VerifyTx() { if(busy)return; try { var h=hash.Text.Trim().ToUpperInvariant(); if(!Regex.IsMatch(h,@"^[A-F0-9]{64}$"))throw new Exception(UiLang.T("Txhash non valido.")); SetBusy(true); receipt.Text=UiLang.T("Ricerca in corso..."); var text=await Task.Run(()=>{CheckNetwork();var raw=RunCli("query tx "+h+" --node "+Rpc+" --output json");var r=Parse(raw);long height;int code; if(!Int64.TryParse(S(r,"height"),out height)||!Int32.TryParse(S(r,"code"),out code)||!String.Equals(S(r,"txhash"),h,StringComparison.OrdinalIgnoreCase))throw new Exception(UiLang.T("Risposta transazione incompleta."));return (height>0?(code==0?UiLang.T("CONFERMATA ON-CHAIN"):UiLang.T("INCLUSA MA FALLITA")):UiLang.T("NON CONFERMATA"))+UiLang.T("\r\nBlocco: ")+height+" | Code: "+code+"\r\nTimestamp: "+S(r,"timestamp")+"\r\n\r\n"+raw;}); receipt.Text=text; status.Text=UiLang.T("Verifica transazione completata."); } catch(Exception ex){receipt.Text=UiLang.T("Non verificata. Un hash non trovato non prova che l'invio sia fallito. Non ripetere alla cieca."); Error(ex);} finally{SetBusy(false);} }
    private async void RefreshValidators() { if(busy)return; try {SetBusy(true);validators.Text=UiLang.T("Lettura in corso...");var text=await Task.Run(()=>{var h=CheckNetwork();var r=Get("/validators?height="+h+"&per_page=100");var list=r["validators"] as object[];if(list==null)throw new Exception(UiLang.T("Lista validatori non valida."));var sb=new StringBuilder();sb.AppendLine(UiLang.T("Blocco: ")+h+UiLang.T(" | Totale validatori: ")+S(r,"total"));sb.AppendLine();foreach(var v in list){var d=(Dictionary<string,object>)v;sb.AppendLine(S(d,"address"));sb.AppendLine("Voting power: "+S(d,"voting_power"));sb.AppendLine();}return sb.ToString();});validators.Text=text;status.Text=UiLang.T("Set di consenso letto.");}catch(Exception ex){validators.Text="—";Error(ex);}finally{SetBusy(false);} }
}

// A dedicated Windows console lets Go receive Ctrl+C and flush its databases.
internal static class NodeConsole {
    [StructLayout(LayoutKind.Sequential,CharSet=CharSet.Unicode)]
    private struct StartupInfo {
        public int cb; public string lpReserved,lpDesktop,lpTitle;
        public int dwX,dwY,dwXSize,dwYSize,dwXCountChars,dwYCountChars,dwFillAttribute,dwFlags;
        public short wShowWindow,cbReserved2; public IntPtr lpReserved2,hStdInput,hStdOutput,hStdError;
    }
    [StructLayout(LayoutKind.Sequential)] private struct ProcessInfo { public IntPtr hProcess,hThread; public int dwProcessId,dwThreadId; }
    [DllImport("kernel32.dll",CharSet=CharSet.Unicode,SetLastError=true)]
    private static extern bool CreateProcess(string application,StringBuilder command,IntPtr processAttributes,IntPtr threadAttributes,bool inheritHandles,uint flags,IntPtr environment,string directory,ref StartupInfo startup,out ProcessInfo process);
    [DllImport("kernel32.dll",SetLastError=true)] private static extern bool CloseHandle(IntPtr h);
    [DllImport("kernel32.dll",SetLastError=true)] private static extern bool AttachConsole(uint pid);
    [DllImport("kernel32.dll",SetLastError=true)] private static extern bool FreeConsole();
    [DllImport("kernel32.dll",SetLastError=true)] private static extern bool SetConsoleCtrlHandler(IntPtr handler,bool add);
    [DllImport("kernel32.dll",SetLastError=true)] private static extern uint GetConsoleProcessList([Out] uint[] list,uint count);
    [DllImport("kernel32.dll",SetLastError=true)] private static extern bool GenerateConsoleCtrlEvent(uint ctrlEvent,uint processGroupId);
    internal static Process Start(string exe,string home) {
        var si=new StartupInfo(); si.cb=Marshal.SizeOf(typeof(StartupInfo)); si.lpTitle="AURUM Full Node WAN - Node log"; si.dwFlags=1; si.wShowWindow=2;
        ProcessInfo pi; var old=Environment.GetEnvironmentVariable("GOMAXPROCS");
        try {
            Environment.SetEnvironmentVariable("GOMAXPROCS","2");
            if(!CreateProcess(exe,new StringBuilder("\""+exe+"\" start --home \""+home+"\""),IntPtr.Zero,IntPtr.Zero,false,0x10,IntPtr.Zero,Path.GetDirectoryName(exe),ref si,out pi))throw new Win32Exception(Marshal.GetLastWin32Error());
        } finally { Environment.SetEnvironmentVariable("GOMAXPROCS",old); }
        try { return Process.GetProcessById(pi.dwProcessId); } finally { CloseHandle(pi.hThread); CloseHandle(pi.hProcess); }
    }
    internal static int Signal(int pid) {
        try {
            using(var target=Process.GetProcessById(pid)) {
                if(target.HasExited||!String.Equals(target.MainModule.FileName,Path.Combine(AppDomain.CurrentDomain.BaseDirectory,"aurumd-testnet2-windows-amd64.exe"),StringComparison.OrdinalIgnoreCase))return 2;
                if(!AttachConsole((uint)pid))return 3;
                try {
                    if(!SetConsoleCtrlHandler(IntPtr.Zero,true))return 4;
                    var list=new uint[8]; uint count=GetConsoleProcessList(list,(uint)list.Length);
                    uint self=(uint)Process.GetCurrentProcess().Id;
                    if(count!=2||!((list[0]==self&&list[1]==(uint)pid)||(list[1]==self&&list[0]==(uint)pid)))return 5;
                    if(!GenerateConsoleCtrlEvent(0,0))return 6;
                    System.Threading.Thread.Sleep(500); return 0;
                } finally { FreeConsole(); }
            }
        } catch { return 7; }
    }
}
