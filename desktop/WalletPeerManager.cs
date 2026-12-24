using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Net;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using System.Windows.Forms;

internal sealed partial class WalletForm {
    private List<string> GetSecureCandidates(){
        if(!Directory.Exists(nodeHome))return new List<string>(pendingSecurePeers);
        return VerifySecureNodeConfig();
    }
    private void RequireStoppedForPeerEdit(){
        if(busy||nodeOperation||closing||IsOwnedRunning()||PortUsed(45656)||PortUsed(45657)||PortUsed(59093))
            throw new Exception(UiLang.Pick("Ferma prima il nodo AURUM.","Stop the AURUM node first.","Deten primero el nodo AURUM."));
        var nodes=Process.GetProcessesByName(Path.GetFileNameWithoutExtension(cli));
        try{if(nodes.Length!=0)throw new Exception("Un processo aurumd e ancora attivo.");}
        finally{foreach(var p in nodes)p.Dispose();}
    }
    // Authorized manual changes are limited to validated public transport endpoints.
    // No signer, remote RPC, execution of user strings, service change or legacy migration.
    private void SaveSecureCandidates(List<string> items){
        RequireStoppedForPeerEdit();
        var validated=SecureWalletPeerPolicy.ValidateManual(items,NodeId);
        if(!Directory.Exists(nodeHome)){
            pendingSecurePeers.Clear();pendingSecurePeers.AddRange(validated);return;
        }
        VerifySecureNodeConfig();
        string cfg=Path.Combine(nodeHome,"config","config.toml"),app=Path.Combine(nodeHome,"config","app.toml");
        string original=File.ReadAllText(cfg);
        string temp=cfg+".peer-edit-"+Guid.NewGuid().ToString("N");
        string backup=cfg+".pre-peer-edit-"+DateTime.UtcNow.ToString("yyyyMMddHHmmss")+"-"+Guid.NewGuid().ToString("N")+".bak";
        // Only replace the secure node's config after all checks pass. Keep the previous file.
        File.Copy(cfg,temp,false);
        try{
            SetToml(temp,"p2p","persistent_peers",SecureWalletPeerPolicy.Q(SecureWalletPeerPolicy.Persistent(validated)));
            SetToml(temp,"p2p","max_num_outbound_peers",SecureWalletPeerPolicy.OutboundTarget(validated.Count).ToString(System.Globalization.CultureInfo.InvariantCulture));
            SecureWalletPeerPolicy.VerifyConfig(File.ReadAllLines(temp),File.ReadAllLines(app),nodeMoniker,NodeId);
            RequireStoppedForPeerEdit();
            if(File.ReadAllText(cfg)!=original)throw new Exception("Configurazione cambiata durante la modifica: nessuna sostituzione.");
            File.Replace(temp,cfg,backup);
            VerifySecureNodeConfig();
        }finally{if(File.Exists(temp))File.Delete(temp);}
    }
    private static string DescribeSecurePeer(Dictionary<string,object> peer,List<string> manual,bool trusted){
        var info=D(peer,"node_info");string id=S(info,"id"),remote=S(peer,"remote_ip");IPAddress ip;
        if(S(info,"network")!=Chain||!Regex.IsMatch(id,@"^[a-fA-F0-9]{40}$")||
            !IPAddress.TryParse(remote,out ip)||!PeerLabPolicy.IsPublicIPv4(ip)||
            !String.Equals(S(peer,"is_outbound"),"True",StringComparison.OrdinalIgnoreCase))
            return "UNVERIFIED | metadata non conformi";
        string label=trusted?"PINNED VERIFIED":(id.Equals(PublicGatewayPeerId,StringComparison.OrdinalIgnoreCase)?"PINNED / NOT VERIFIED":
            (id.Equals(SecureWalletPeerPolicy.G2Id,StringComparison.OrdinalIgnoreCase)||id.Equals(SecureWalletPeerPolicy.DiscoveryId,StringComparison.OrdinalIgnoreCase)?"BOOTSTRAP / TRANSPORT":
            (manual.Exists(p=>p.StartsWith(id+"@",StringComparison.OrdinalIgnoreCase))?"MANUAL / TRANSPORT":"OBSERVED / DISCOVERED CANDIDATE")));
        string name=Regex.Replace(S(info,"moniker"),@"[\x00-\x1f\x7f\u202a-\u202e\u2066-\u2069]","?");
        if(name.Length>64)name=name.Substring(0,64);
        return label+" | "+name+" | "+id+" | "+ip;
    }
    private void ShowSecurePeerManager(){
        if(busy||nodeOperation||closing)return;
        var manual=GetSecureCandidates();
        using(var dialog=new Form {
            Text="AURUM | Secure Peer Manager",ClientSize=new Size(900,635),
            MinimumSize=new Size(790,565),StartPosition=FormStartPosition.CenterParent,
            BackColor=Bg,ForeColor=Fg,Font=new Font("Segoe UI",10)
        }){
            var layout=new TableLayoutPanel{Dock=DockStyle.Fill,Padding=new Padding(16),ColumnCount=1,RowCount=8};
            foreach(int h in new[]{35,66,96,34,42,88,40})layout.RowStyles.Add(new RowStyle(SizeType.Absolute,h));
            layout.RowStyles.Add(new RowStyle(SizeType.Percent,100));
            layout.Controls.Add(L("SECURE PEER MANAGER",19,Gold),0,0);
            layout.Controls.Add(L(UiLang.Pick(
                "PEX automatico. Le connessioni aggiuntive sono solo trasporto: non autorizzano il wallet. Ferma il nodo per modificare i candidati manuali; le modifiche si applicano al prossimo avvio.",
                "Automatic PEX. Additional connections are transport only and cannot authorize the wallet. Stop the node to edit manual candidates; changes take effect on the next start.",
                "PEX automatico. Las conexiones adicionales solo son transporte y no autorizan la cartera. Deten el nodo para editar candidatos manuales; se aplican al iniciar."),10,Fg),0,1);
            var defaults=new TextBox();StyleOutput(defaults);
            defaults.Text="PINNED (DNS verified separately): "+SecureWalletPeerPolicy.G1+"\r\nBOOTSTRAP: "+SecureWalletPeerPolicy.G2+"\r\nDISCOVERY: "+SecureWalletPeerPolicy.Discovery;
            layout.Controls.Add(defaults,0,2);
            layout.Controls.Add(L(UiLang.Pick("Candidati manuali: NodeID@IPv4:porta (max 4)","Manual candidates: NodeID@IPv4:port (max 4)","Candidatos manuales: NodeID@IPv4:puerto (max 4)"),10,Muted),0,3);
            var input=new TextBox{Dock=DockStyle.Fill,MaxLength=100};StyleInput(input);
            var controls=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=3,RowCount=1};
            controls.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100));controls.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,140));controls.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,120));
            var add=new Button{Text=UiLang.Pick("Aggiungi","Add","Agregar"),Dock=DockStyle.Fill,BackColor=Gold,ForeColor=Bg};
            var remove=new Button{Text=UiLang.Pick("Rimuovi","Remove","Quitar"),Dock=DockStyle.Fill,BackColor=PanelBg,ForeColor=Fg};
            controls.Controls.Add(input,0,0);controls.Controls.Add(add,1,0);controls.Controls.Add(remove,2,0);layout.Controls.Add(controls,0,4);
            var candidateList=new ListBox{Dock=DockStyle.Fill,BackColor=PanelBg,ForeColor=Fg};
            layout.Controls.Add(candidateList,0,5);
            var refresh=new Button{Text=UiLang.Pick("Aggiorna peer connessi (RPC locale)","Refresh connected peers (local RPC)","Actualizar pares conectados (RPC local)"),Dock=DockStyle.Fill,BackColor=Gold,ForeColor=Bg};
            layout.Controls.Add(refresh,0,6);
            var details=new TextBox();StyleOutput(details);layout.Controls.Add(details,0,7);
            dialog.Controls.Add(layout);
            Action render=delegate{
                candidateList.Items.Clear();foreach(var p in manual)candidateList.Items.Add(p);
                bool canEdit=true;try{RequireStoppedForPeerEdit();}catch{canEdit=false;}
                input.Enabled=add.Enabled=remove.Enabled=canEdit;
            };
            render();
            add.Click+=delegate{
                try{
                    var next=new List<string>(manual){PeerLabPolicy.ParseManual(input.Text)};
                    next=SecureWalletPeerPolicy.ValidateManual(next,NodeId);
                    if(MessageBox.Show(dialog,UiLang.Pick("Aggiungere questo candidato non fidato al prossimo avvio?","Add this untrusted candidate on next start?","Agregar este candidato no confiable al proximo inicio?")+"\r\n"+next[next.Count-1],"AURUM",MessageBoxButtons.OKCancel)!=DialogResult.OK)return;
                    SaveSecureCandidates(next);manual=next;input.Clear();render();
                    details.Text=Directory.Exists(nodeHome)?"Salvato per il prossimo avvio. Nessuna promozione di fiducia.":"In attesa della prima inizializzazione in questa sessione.";
                }catch(Exception ex){MessageBox.Show(dialog,ex.Message,"AURUM",MessageBoxButtons.OK,MessageBoxIcon.Warning);}
            };
            remove.Click+=delegate{
                int i=candidateList.SelectedIndex;if(i<0)return;
                try{
                    var next=new List<string>(manual);next.RemoveAt(i);
                    if(MessageBox.Show(dialog,UiLang.Pick("Rimuovere dai candidati persistenti? PEX potra ancora riscoprire il nodo.","Remove from persistent candidates? PEX can rediscover this node.","Quitar de candidatos persistentes? PEX podra redescubrirlo."),"AURUM",MessageBoxButtons.OKCancel)!=DialogResult.OK)return;
                    SaveSecureCandidates(next);manual=next;render();details.Text="Candidato persistente rimosso; non e una banlist PEX.";
                }catch(Exception ex){MessageBox.Show(dialog,ex.Message,"AURUM",MessageBoxButtons.OK,MessageBoxIcon.Warning);}
            };
            bool reading=false;
            Func<Task> read=async delegate{
                if(reading||dialog.IsDisposed)return;
                reading=true;refresh.Enabled=false;
                try{
                    var snapshot=await Task.Run(()=>{
                        var sb=new StringBuilder();
                        sb.AppendLine("PEX configurato: true | target outbound: "+SecureWalletPeerPolicy.OutboundTarget(manual.Count)+" | inbound: 0");
                        sb.AppendLine("Home: "+nodeHome);
                        if(!PortUsed(45657)){sb.AppendLine("RPC inattivo; avvia il nodo dal wallet.");return sb.ToString();}
                        var status=Get("/status");RequireNodeIdentity(status);
                        var checkedManual=VerifySecureNodeConfig();
                        var net=Get("/net_info");sb.AppendLine("Chain: "+Chain+" | Node: "+NodeId);
                        sb.AppendLine("Connected (RPC): "+S(net,"n_peers"));
                        IPAddress[] ips=null;
                        try{ips=RequirePublicGateway();}catch{sb.AppendLine("Pinned DNS verification unavailable; no wallet authorization.");}
                        object value;var peers=net.TryGetValue("peers",out value)?value as object[]:null;int shown=0;
                        if(peers!=null)foreach(var item in peers){
                            if(shown++>=30)break;
                            var peer=item as Dictionary<string,object>;if(peer==null)continue;
                            sb.AppendLine(DescribeSecurePeer(peer,checkedManual,IsOwnedRunning()&&IsTrustedGatewayPeer(peer,ips)));
                        }
                        sb.AppendLine("Wallet access: existing independent network gate; peer count alone grants no access.");
                        return sb.ToString();
                    });
                    if(!dialog.IsDisposed)details.Text=snapshot;
                }catch(Exception ex){if(!dialog.IsDisposed)details.Text="RPC / config non verificati: "+ex.Message;}
                finally{reading=false;if(!dialog.IsDisposed){refresh.Enabled=true;render();}}
            };
            refresh.Click+=async delegate{await read();};
            dialog.Shown+=async delegate{await read();};
            dialog.ShowDialog(this);
        }
    }
}
