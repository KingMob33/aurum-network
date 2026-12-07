using System;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Net;
using System.Threading;
using System.Runtime.InteropServices;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

internal sealed partial class WalletForm {
    private const string ChatUrl="http://127.0.0.1:18788/";
    private const string ChatSha="C680F381F91A1DCE51861D7641FC7DD58DD8611CD570A7A3265A22F087A9B038";
    private const string ChatHistoryProfile="testnet-2";
    private WebView2 chatView;
    private Label chatStatus;
    private bool chatOpening;
    private Task<int> chatStartup;
    private bool renewalActivation;
    private static int ownedChatPid;
    private static string ownedChatWallet="";
    private static string ownedChatCertHash="";
    private string chatWalletLock="";
    private static DateTime ownedChatStartUtc;
    private const string SignerSha="48B398AE935F67F8FCC64A3BFCB0CD5ECEDDBF809029832A0878B841C2B208DD";
    private const string DirectoryCaSha="2a2f8414b80a447ae94c2deae35734a6dd5e87e8053768527155c07deaadd6a9";
    private bool ChatStarting { get { return chatPaymentReading || chatOpening || (chatStartup!=null && !chatStartup.IsCompleted); } }
    private static string ChatArg(string path) {
        if(path.IndexOf('"')>=0 || path.EndsWith("\\") || path.EndsWith("/"))throw new Exception(UiLang.T("Percorso chat non valido."));
        return "\""+path+"\"";
    }
    private static string RequiredChatSetting(string name) {
        string value=Environment.GetEnvironmentVariable(name);

        if(!String.IsNullOrWhiteSpace(value))
            return value;

        switch(name) {
            case "AURUM_RELAY_MULTIADDR":
                return "/ip4/144.24.241.73/tcp/18105/p2p/12D3KooWSq2PP5u4X9nhkkFbptsfTmR2pp1Z3qDSYduUjNW2djZn";
            case "AURUM_DIRECTORY_ORIGIN":
                return "https://144.24.241.73:18108";
            default:
                throw new Exception("Unknown chat setting: "+name);
        }
    }
    private static string ConfiguredDirectoryOrigin() {
        string value=RequiredChatSetting("AURUM_DIRECTORY_ORIGIN"); Uri u;
        if(!Uri.TryCreate(value,UriKind.Absolute,out u)||u.Scheme!="https"||String.IsNullOrEmpty(u.Host)||!String.IsNullOrEmpty(u.UserInfo)||!String.IsNullOrEmpty(u.Query)||!String.IsNullOrEmpty(u.Fragment)||u.AbsolutePath!="/")throw new Exception("Invalid HTTPS directory origin.");
        return u.GetLeftPart(UriPartial.Authority);
    }
    private static int EnsureChatEngine(string expectedWallet) {
        int pid=ChatListenerPid(false);

        foreach(string name in new[]{"AurumChat-v07","AurumChat-v071"}) {
            var existing=Process.GetProcessesByName(name);
            try { if(existing.Length>0)throw new Exception(UiLang.T("Motore Chat gia presente. Arresta la versione precedente prima di migrare, oppure attendi e riprova.")); }
            finally { foreach(var p in existing)p.Dispose(); }
        }
        string identity=ConfiguredIdentityPath();
        string dir=Path.GetDirectoryName(identity);
        string exe=Path.Combine(AppDomain.CurrentDomain.BaseDirectory,"AurumChat-v080.exe"), signer=Path.Combine(AppDomain.CurrentDomain.BaseDirectory,"AurumIdentity-v02.exe"), ca=Path.Combine(dir,"directory-ca.crt");
        string key=Path.Combine(dir,"peer-v076.dpapi"), contacts=Path.Combine(dir,"contacts-v07");
        if(!File.Exists(key)||!File.Exists(identity)||!Directory.Exists(contacts))throw new Exception(UiLang.T("Identita, chiave o contatti esistenti non trovati. Nessuna creazione automatica."));
        VerifySha(exe,ChatSha); VerifySha(signer,SignerSha); VerifySha(ca,DirectoryCaSha);
        string certHash=VerifyChatWallet(signer,identity,expectedWallet);

        if(pid>0) {
            CheckChatListener();
            if(ownedChatWallet!=expectedWallet ||
               ownedChatCertHash!=certHash)
                throw new Exception("Chat identity mismatch.");
            return pid;
        }
        if(PortUsed(18788))throw new Exception(UiLang.T("Porta Chat occupata durante il controllo."));
        string args="-key "+ChatArg(key)+" -identity "+ChatArg(identity)+" -signer "+ChatArg(signer)+" -contacts "+ChatArg(contacts)+" -web 127.0.0.1:18788 -relay "+ChatArg(RequiredChatSetting("AURUM_RELAY_MULTIADDR"))+" -directory "+ChatArg(ConfiguredDirectoryOrigin())+" -directory-ca "+ChatArg(ca)+" -auto-refresh-contacts";
        var startInfo=new ProcessStartInfo(exe,args) {
            WorkingDirectory=dir,
            UseShellExecute=false,
            CreateNoWindow=false,
            WindowStyle=ProcessWindowStyle.Minimized
        };
        startInfo.EnvironmentVariables["AURUM_CHAT_HISTORY_PROFILE"]=ChatHistoryProfile;
        using(var p=Process.Start(startInfo)) {
            if(p==null)throw new Exception(UiLang.T("Avvio Chat non riuscito."));
            ownedChatPid=p.Id; ownedChatStartUtc=p.StartTime.ToUniversalTime();
            ownedChatWallet=expectedWallet;
            ownedChatCertHash=certHash;
            var clock=Stopwatch.StartNew();
            while(clock.ElapsedMilliseconds<30000) {
                if(p.HasExited)throw new Exception(UiLang.T("Motore Chat terminato: codice ")+p.ExitCode+UiLang.T(". Controlla la configurazione e l'identita."));
                pid=ChatListenerPid(false);
                if(pid>0) {
                    if(pid!=p.Id)throw new Exception(UiLang.T("Listener Chat non appartiene al motore appena avviato."));
                    CheckChatListener();
                    if(RenewalHash(identity)!=certHash)
                        throw new Exception("Identity changed during startup.");
                    return pid;
                }
                Thread.Sleep(250);
            }
            throw new Exception(UiLang.T("Chat non ancora in ascolto. Nessun arresto forzato: controlla la console e riprova."));
        }
    }
    private Task<int> EnsureChatReadyAsync() {
        // Shared by startup and tab opening: never launch twice from this form.
        if(renewalActivation)throw new Exception("Identity renewal in progress.");
        if(busy||nodeOperation||closing)
            throw new Exception("Wallet operation in progress.");
        string wallet=Address();
        var certificate=ReadRenewalCertificate(ConfiguredIdentityPath());
        if(certificate.Wallet!=wallet)
            throw new Exception("Selected wallet does not match Chat identity.");
        LockChatWallet(wallet);
        if(chatStartup==null || chatStartup.IsCompleted)
            chatStartup=Task.Run(()=>EnsureChatEngine(wallet));
        return chatStartup;
    }
    [DllImport("iphlpapi.dll", SetLastError=true)]
    private static extern uint GetExtendedTcpTable(IntPtr table, ref int size, bool order, int af, int tableClass, uint reserved);
    // IPv4 TCP_TABLE_OWNER_PID_LISTENER = 3; rows have six DWORD fields.
    private static int ChatListenerPid(bool required=true) {
        int size=0; uint rc=GetExtendedTcpTable(IntPtr.Zero,ref size,false,2,3,0);
        if(rc!=122 || size<4)throw new Exception(UiLang.T("Impossibile verificare la porta chat."));
        IntPtr ptr=Marshal.AllocHGlobal(size);
        try {
            rc=GetExtendedTcpTable(ptr,ref size,false,2,3,0);
            if(rc!=0)throw new Exception(UiLang.T("Impossibile verificare il processo chat."));
            int count=Marshal.ReadInt32(ptr), found=0;
            if(count<0 || count>(size-4)/24)throw new Exception(UiLang.T("Tabella TCP non valida."));
            for(int i=0;i<count;i++) {
                int off=4+i*24;
                int port=(ushort)IPAddress.NetworkToHostOrder((short)Marshal.ReadInt32(ptr,off+8));
                if(port!=18788)continue;
                byte[] ip=BitConverter.GetBytes(Marshal.ReadInt32(ptr,off+4));
                if(ip[0]!=127 || ip[1]!=0 || ip[2]!=0 || ip[3]!=1 || found!=0)
                    throw new Exception(UiLang.T("Listener chat inatteso o multiplo."));
                found=Marshal.ReadInt32(ptr,off+20);
            }
            if(found<=0 && required)throw new Exception(UiLang.T("Motore Chat non in ascolto."));
            return found;
        } finally { Marshal.FreeHGlobal(ptr); }
    }
    private static void CheckChatListener() {
        int pid=ChatListenerPid();
        using(var p=Process.GetProcessById(pid)) {
            string path=p.MainModule.FileName;
            if(pid!=ownedChatPid ||
               p.StartTime.ToUniversalTime()!=ownedChatStartUtc ||
               !String.Equals(path,
                   Path.Combine(AppDomain.CurrentDomain.BaseDirectory,"AurumChat-v080.exe"),
                   StringComparison.OrdinalIgnoreCase))
                throw new Exception("External or unexpected Chat process.");
            VerifySha(path,ChatSha);
            if(p.HasExited || ChatListenerPid()!=pid)throw new Exception(UiLang.T("Il servizio chat e cambiato."));
        }
    }
    private static bool ChatOrigin(string value) {
        Uri u;
        return Uri.TryCreate(value,UriKind.Absolute,out u)&&u.Scheme=="http"&&u.Host=="127.0.0.1"&&u.Port==18788&&String.IsNullOrEmpty(u.UserInfo);
    }
    private void BuildChatTab(TabPage tab) {
        var panel=new TableLayoutPanel { Dock=DockStyle.Fill, BackColor=PanelBg, ColumnCount=1, RowCount=6, Padding=new Padding(8) };
        panel.RowStyles.Add(new RowStyle(SizeType.Absolute,40));
        panel.RowStyles.Add(new RowStyle(SizeType.Absolute,36));
        panel.RowStyles.Add(new RowStyle(SizeType.Absolute,42));
        panel.RowStyles.Add(new RowStyle(SizeType.Absolute,28));
        panel.RowStyles.Add(new RowStyle(SizeType.Absolute,31));
        panel.RowStyles.Add(new RowStyle(SizeType.Percent,100));
        var connect=new Button {Text=UiLang.T("Apri / riprova Chat locale"),Dock=DockStyle.Fill,BackColor=Gold,ForeColor=Color.Black,FlatStyle=FlatStyle.Flat};
        chatStatus=L("Chat v0.8.0 - Open explicitly. Wallet locked until exit.",9,Muted);
        chatView=new WebView2 {Dock=DockStyle.Fill,Visible=false};
        panel.Controls.Add(connect,0,0); panel.Controls.Add(chatStatus,0,1); BuildChatPayment(panel); panel.Controls.Add(chatView,0,5); tab.Controls.Add(panel);
        Func<Task> openChat=async delegate {
            if(closing)return;
            if(chatOpening||renewalActivation||busy||nodeOperation) {
                chatStatus.Text=UiLang.Pick(
                    "Operazione in corso. Riprova.",
                    "Operation in progress. Retry.",
                    "Operacion en curso. Reintenta.");
                return;
            }
            if(!File.Exists(Path.Combine(PublicAlphaData,"chat-launch-v051.txt"))) {
                string guidance=UiLang.Pick(
                    "Prima attiva la Chat in Sicurezza > Attiva Chat.",
                    "First activate Chat in Security > Activate Chat.",
                    "Primero activa Chat en Seguridad > Activar Chat.");
                chatStatus.Text=guidance;
                MessageBox.Show(this,guidance,"AURUM",
                    MessageBoxButtons.OK,MessageBoxIcon.Information);
                return;
            }
            chatOpening=true; connect.Enabled=false; chatView.Visible=false;
            try {
                await EnsureChatReadyAsync();
                if(closing)return;
                if(chatView.CoreWebView2==null) {
                    string data=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),"AurumDesktopTestnet2","chat-webview-v053");
                    var env=await CoreWebView2Environment.CreateAsync(null,data);
                    if(closing)return;
                    await chatView.EnsureCoreWebView2Async(env);
                    if(closing)return;
                    var core=chatView.CoreWebView2;
                    core.Settings.AreHostObjectsAllowed=false;
                    core.Settings.IsWebMessageEnabled=false;
                    core.Settings.AreDevToolsEnabled=false;
                    core.Settings.AreDefaultContextMenusEnabled=false;
                    core.Settings.IsPasswordAutosaveEnabled=false;
                    core.Settings.IsGeneralAutofillEnabled=false;
                    core.NavigationStarting+=delegate(object sender,CoreWebView2NavigationStartingEventArgs e){if(!ChatOrigin(e.Uri))e.Cancel=true;};
                    core.FrameNavigationStarting+=delegate(object sender,CoreWebView2NavigationStartingEventArgs e){e.Cancel=true;};
                    core.NewWindowRequested+=delegate(object sender,CoreWebView2NewWindowRequestedEventArgs e){e.Handled=true;};
                    core.PermissionRequested+=delegate(object sender,CoreWebView2PermissionRequestedEventArgs e){e.State=CoreWebView2PermissionState.Deny;};
                    core.DownloadStarting+=delegate(object sender,CoreWebView2DownloadStartingEventArgs e){e.Cancel=true;};
                    core.AddWebResourceRequestedFilter("*",CoreWebView2WebResourceContext.All);
                    core.WebResourceRequested+=delegate(object sender,CoreWebView2WebResourceRequestedEventArgs e){if(!ChatOrigin(e.Request.Uri))e.Response=core.Environment.CreateWebResourceResponse(new MemoryStream(),403,"Forbidden","");};
                    core.NavigationCompleted+=delegate(object sender,CoreWebView2NavigationCompletedEventArgs e) {
                        chatStatus.Text=e.IsSuccess?
                            UiLang.Pick(
                                "Chat aperta. Pubblicazione: Find wallet online.",
                                "Chat open. Publication: Find wallet online.",
                                "Chat abierta. Publicacion: Find wallet online."):
                            UiLang.T("Chat locale non raggiungibile.");
                        if(e.IsSuccess&&!closing)
                            status.Text=UiLang.Pick(
                                "CHAT LOCALE APERTA - controlla lo stato nella Chat",
                                "LOCAL CHAT OPEN - check status in Chat",
                                "CHAT LOCAL ABIERTA - comprueba el estado en Chat");
                    };
                }
                await Task.Run(()=>CheckChatListener());
                await RefreshChatBadgeAsync(true);
                if(closing)return;
                chatView.Visible=true; chatView.CoreWebView2.Navigate(ChatUrl);
            } catch(Exception ex) {if(!closing){chatStatus.Text=UiLang.T("Chat non disponibile: ")+ex.Message; chatView.Visible=false;}}
            finally {chatOpening=false; if(!closing)connect.Enabled=true;}
        };
        connect.Click+=async delegate { await openChat(); };

    }
}
