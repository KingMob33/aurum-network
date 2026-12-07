using System;
using System.Collections.Generic;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Globalization;
using System.Threading.Tasks;
using System.Windows.Forms;

// Native pages and SelectedIndexChanged events stay intact. The sidebar is the only visible
// main navigation; the small native header is suppressed without reparenting live WebView2.
internal sealed class PageDeck : TabControl {
    public PageDeck() { Appearance=TabAppearance.FlatButtons; SizeMode=TabSizeMode.Fixed; ItemSize=new Size(1,1); TabStop=false; DrawMode=TabDrawMode.OwnerDrawFixed; }
    protected override void WndProc(ref Message m) {
        if(m.Msg==0x1328 && !DesignMode){m.Result=(IntPtr)1;return;} // TCM_ADJUSTRECT
        base.WndProc(ref m);
    }
    protected override void OnDrawItem(DrawItemEventArgs e){using(var b=new SolidBrush(Color.FromArgb(18,20,24)))e.Graphics.FillRectangle(b,e.Bounds);}
}
internal sealed class AurumMark : Control {
    public AurumMark(){SetStyle(ControlStyles.UserPaint|ControlStyles.AllPaintingInWmPaint|ControlStyles.OptimizedDoubleBuffer,true);AccessibleName="AURUM";}
    protected override void OnPaint(PaintEventArgs e){
        base.OnPaint(e);var g=e.Graphics;g.SmoothingMode=SmoothingMode.AntiAlias;
        float s=Math.Min(Width,Height)-8;if(s<10)return;float x=(Width-s)/2,y=(Height-s)/2;
        var p=new[]{new PointF(x+s*.5f,y),new PointF(x+s*.94f,y+s*.24f),new PointF(x+s*.94f,y+s*.76f),new PointF(x+s*.5f,y+s),new PointF(x+s*.06f,y+s*.76f),new PointF(x+s*.06f,y+s*.24f)};
        using(var pen=new Pen(Color.FromArgb(220,188,113),2))g.DrawPolygon(pen,p);
        using(var f=new Font("Segoe UI",s*.32f,FontStyle.Bold,GraphicsUnit.Pixel))using(var b=new SolidBrush(Color.FromArgb(220,188,113)))using(var sf=new StringFormat{Alignment=StringAlignment.Center,LineAlignment=StringAlignment.Center})g.DrawString("Au",f,b,new RectangleF(x,y,s,s),sf);
    }
}
internal sealed class AllocationStrip : Control {
    private decimal[] values=new decimal[0];
    private readonly Color[] colors={Color.FromArgb(220,188,113),Color.FromArgb(99,179,133),Color.FromArgb(105,154,212)};
    public AllocationStrip(){SetStyle(ControlStyles.UserPaint|ControlStyles.AllPaintingInWmPaint|ControlStyles.OptimizedDoubleBuffer,true);AccessibleName=UiLang.T("Distribuzione AUR");}
    public void SetValues(params decimal[] v){values=v??new decimal[0];Invalidate();}
    protected override void OnPaint(PaintEventArgs e){base.OnPaint(e);e.Graphics.Clear(Color.FromArgb(41,45,52));decimal sum=0;foreach(var v in values)sum+=v;if(sum<=0)return;decimal acc=0;int left=0;for(int i=0;i<values.Length;i++){acc+=values[i];int right=(int)(acc*Width/sum);using(var b=new SolidBrush(colors[i%colors.Length]))e.Graphics.FillRectangle(b,left,0,Math.Max(0,right-left),Height);left=right;}}
}
internal sealed class ConsensusBars : Control {
    private List<Tuple<string,decimal>> powers=new List<Tuple<string,decimal>>();
    public ConsensusBars(){SetStyle(ControlStyles.UserPaint|ControlStyles.AllPaintingInWmPaint|ControlStyles.OptimizedDoubleBuffer,true);AccessibleName=UiLang.T("Quote potere di consenso");}
    public void SetPowers(List<Tuple<string,decimal>> p){powers=p==null?new List<Tuple<string,decimal>>():new List<Tuple<string,decimal>>(p);powers.Sort((a,b)=>b.Item2.CompareTo(a.Item2));Invalidate();}
    protected override void OnPaint(PaintEventArgs e){
        base.OnPaint(e);var g=e.Graphics;g.Clear(Color.FromArgb(18,20,24));
        using(var brush=new SolidBrush(Color.FromArgb(235,235,237)))using(var gold=new SolidBrush(Color.FromArgb(220,188,113)))using(var track=new SolidBrush(Color.FromArgb(43,47,55)))using(var font=new Font("Segoe UI",9)){
            g.DrawString(UiLang.T("QUOTE CONSENSO"),font,gold,7,5);decimal sum=0;foreach(var p in powers)sum+=p.Item2;if(sum<=0){g.DrawString(UiLang.T("Dati non verificati"),font,brush,7,25);return;}
            int row=24,shown=Math.Min(powers.Count,Math.Max(0,(Height-40)/row));
            for(int i=0;i<shown;i++){var p=powers[i];int y=23+i*row;decimal pct=100*p.Item2/sum;string id=p.Item1.Substring(0,Math.Min(8,p.Item1.Length));g.DrawString(id+"…  "+pct.ToString("0.00",CultureInfo.InvariantCulture)+"%",font,brush,7,y);int w=Math.Max(0,Width-16);g.FillRectangle(track,8,y+17,w,4);g.FillRectangle(gold,8,y+17,(int)(w*pct/100),4);}
            if(shown<powers.Count)g.DrawString(UiLang.T("Altri: dettagli a destra"),font,brush,7,23+shown*row);
        }
    }
}
internal sealed partial class WalletForm {
    private TabPage dashboardPage;
    private TabControl shellTabs;
    private Label shellHeading, shellNode, shellChat, dashStatus, dashTotal, dashAvailable, dashDelegated, dashUnbond, dashReward;
    private AllocationStrip dashAllocation;
    private DateTime dashboardAttempt=DateTime.MinValue, dashboardVerified=DateTime.MinValue, chatBadgeAttempt=DateTime.MinValue;
    private bool dashboardReading, chatBadgeReading;
    private long dashboardEpoch;
    private static readonly Color Rail=Color.FromArgb(13,15,18), RailSelected=Color.FromArgb(58,49,32);
    private static readonly string[] ShellIcons={"\uE80F","\uE8C7","\uE8BD","\uE81C","\uE9D9","\uE9D2","\uE721","\uE839","\uE968","\uE72E"};
    private static Image ShellIcon(string glyph,Color c){
        var bmp=new Bitmap(24,24);using(var g=Graphics.FromImage(bmp))using(var f=new Font("Segoe MDL2 Assets",17,FontStyle.Regular,GraphicsUnit.Pixel))using(var b=new SolidBrush(c))using(var sf=new StringFormat{Alignment=StringAlignment.Center,LineAlignment=StringAlignment.Center}){g.Clear(Color.Transparent);g.DrawString(glyph,f,b,new RectangleF(0,0,24,24),sf);}return bmp;
    }
    private void BuildModernShell(TableLayoutPanel root,TabControl tabs){
        shellTabs=tabs;
        var outer=new TableLayoutPanel{Dock=DockStyle.Fill,BackColor=Bg,ColumnCount=2,RowCount=1,Margin=new Padding(0),Padding=new Padding(0)};
        outer.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,210));outer.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100));outer.RowStyles.Add(new RowStyle(SizeType.Percent,100));
        Controls.Add(outer);outer.Controls.Add(root,1,0);
        var rail=new TableLayoutPanel{Dock=DockStyle.Fill,BackColor=Rail,Padding=new Padding(10,12,10,12),Margin=new Padding(0),ColumnCount=1,RowCount=tabs.TabPages.Count+6};
        rail.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100));rail.RowStyles.Add(new RowStyle(SizeType.Absolute,78));
        var brand=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=2,RowCount=2,Margin=new Padding(0)};brand.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,53));brand.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100));brand.RowStyles.Add(new RowStyle(SizeType.Percent,55));brand.RowStyles.Add(new RowStyle(SizeType.Percent,45));
        var mark=new AurumMark{Dock=DockStyle.Fill,Margin=new Padding(0)};brand.Controls.Add(mark,0,0);brand.SetRowSpan(mark,2);brand.Controls.Add(L("AURUM",16,Gold),1,0);brand.Controls.Add(L("DESKTOP / 067",8,Muted),1,1);rail.Controls.Add(brand,0,0);
        var nav=new List<Button>();
        for(int i=0;i<tabs.TabPages.Count;i++){
            var page=tabs.TabPages[i];rail.RowStyles.Add(new RowStyle(SizeType.Absolute,38));
            var button=new Button{Dock=DockStyle.Fill,Text=page.Text,AccessibleName=page.Text,TextAlign=ContentAlignment.MiddleLeft,ImageAlign=ContentAlignment.MiddleLeft,TextImageRelation=TextImageRelation.ImageBeforeText,Image=ShellIcon(ShellIcons[i%ShellIcons.Length],Gold),Padding=new Padding(7,0,0,0),Margin=new Padding(0,1,0,1),FlatStyle=FlatStyle.Flat,BackColor=Rail,ForeColor=Fg,Font=new Font("Segoe UI",9.5f)};
            button.FlatAppearance.BorderSize=0;button.FlatAppearance.MouseOverBackColor=PanelBg;button.FlatAppearance.MouseDownBackColor=RailSelected;
            button.Click+=delegate{tabs.SelectedTab=page;};nav.Add(button);rail.Controls.Add(button,0,i+1);
        }
        int footer=tabs.TabPages.Count+1;rail.RowStyles.Add(new RowStyle(SizeType.Percent,100));rail.RowStyles.Add(new RowStyle(SizeType.Absolute,58));rail.RowStyles.Add(new RowStyle(SizeType.Absolute,40));rail.RowStyles.Add(new RowStyle(SizeType.Absolute,40));rail.RowStyles.Add(new RowStyle(SizeType.Absolute,24));
        shellNode=L(UiLang.T("NODE / in verifica"),9,Muted);shellChat=L(UiLang.T("CHAT / in verifica"),9,Muted);rail.Controls.Add(shellNode,0,footer+2);rail.Controls.Add(shellChat,0,footer+3);rail.Controls.Add(L(UiLang.T("TESTNET 2 · solo test"),8,Gold),0,footer+4);var languages=new ComboBox{Dock=DockStyle.Fill,DropDownStyle=ComboBoxStyle.DropDownList,BackColor=PanelBg,ForeColor=Fg,Font=new Font("Segoe UI",11),AccessibleName=UiLang.Pick("Language / Lingua","Language","Language / Idioma"),Margin=new Padding(3,2,3,2)};
        languages.Items.AddRange(new object[]{"English","Italiano","Español"});
        string[] languageIds={"en","it","es"};
        int selectedLanguage=Array.IndexOf(languageIds,UiLang.Current);languages.SelectedIndex=selectedLanguage;
        bool changingLanguage=false;
        languages.SelectedIndexChanged+=delegate {
            if(changingLanguage||languages.SelectedIndex<0||languages.SelectedIndex==selectedLanguage)return;
            try { UiLang.Save(languageIds[languages.SelectedIndex]);selectedLanguage=languages.SelectedIndex;
                MessageBox.Show(this,UiLang.Pick("Lingua salvata. Chiudi e riapri AURUM Desktop per applicarla.","Language saved. Close and reopen AURUM Desktop to apply it.","Idioma guardado. Cierra y vuelve a abrir AURUM Desktop para aplicarlo."),"AURUM",MessageBoxButtons.OK,MessageBoxIcon.Information);
            } catch(Exception) { changingLanguage=true;languages.SelectedIndex=selectedLanguage;changingLanguage=false;MessageBox.Show(this,UiLang.Pick("Impossibile salvare la lingua.","Unable to save language.","No se pudo guardar el idioma."),"AURUM",MessageBoxButtons.OK,MessageBoxIcon.Warning); }
        };
        var languagePanel=new TableLayoutPanel{Dock=DockStyle.Fill,BackColor=PanelBg,ColumnCount=1,RowCount=2,Margin=new Padding(0),Padding=new Padding(4,2,4,2)};
        languagePanel.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100));languagePanel.RowStyles.Add(new RowStyle(SizeType.Absolute,23));languagePanel.RowStyles.Add(new RowStyle(SizeType.Percent,100));
        var languageLabel=new Label{Text=UiLang.Pick("LANGUAGE / LINGUA","LANGUAGE","LANGUAGE / IDIOMA"),Dock=DockStyle.Fill,ForeColor=Gold,Font=new Font("Segoe UI",10,FontStyle.Bold),TextAlign=ContentAlignment.MiddleLeft,Margin=new Padding(3,0,0,0)};
        languagePanel.Controls.Add(languageLabel,0,0);languagePanel.Controls.Add(languages,0,1);rail.Controls.Add(languagePanel,0,footer+1);outer.Controls.Add(rail,0,0);
        Action paint=delegate{for(int j=0;j<nav.Count;j++){bool selected=j==tabs.SelectedIndex;nav[j].BackColor=selected?RailSelected:Rail;nav[j].ForeColor=selected?Gold:Fg;nav[j].AccessibleDescription=selected?UiLang.T("Sezione selezionata"):UiLang.T("Apri sezione");}if(shellHeading!=null&&tabs.SelectedTab!=null)shellHeading.Text=tabs.SelectedTab.Text.ToUpperInvariant();};
        tabs.SelectedIndexChanged+=delegate{paint();if(tabs.SelectedTab==dashboardPage){dashboardAttempt=DateTime.MinValue;_=RefreshDashboardAsync();}};paint();
        FormClosed+=delegate{foreach(var b in nav)if(b.Image!=null)b.Image.Dispose();};
    }
    private Label DashboardCard(TableLayoutPanel host,int col,int row,string caption,int size){
        var box=new TableLayoutPanel{Dock=DockStyle.Fill,BackColor=Bg,ColumnCount=1,RowCount=2,Padding=new Padding(9,5,9,5),Margin=new Padding(4)};
        box.RowStyles.Add(new RowStyle(SizeType.Absolute,23));box.RowStyles.Add(new RowStyle(SizeType.Percent,100));box.Controls.Add(L(caption,9,Muted),0,0);var value=L("—",size,Gold);box.Controls.Add(value,0,1);host.Controls.Add(box,col,row);return value;
    }
    private void BuildDashboard(TabPage page,TabControl tabs,TabPage send,TabPage stake,TabPage history,TabPage chat){
        dashboardPage=page;
        var layout=new TableLayoutPanel{Dock=DockStyle.Fill,BackColor=PanelBg,Padding=new Padding(10),ColumnCount=1,RowCount=6};
        foreach(int h in new[]{32,76,76,16,42})layout.RowStyles.Add(new RowStyle(SizeType.Absolute,h));layout.RowStyles.Add(new RowStyle(SizeType.Percent,100));
        dashStatus=L(UiLang.T("Portafoglio · in attesa del nodo verificato"),9,Muted);layout.Controls.Add(dashStatus,0,0);
        var top=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=2,RowCount=1,Margin=new Padding(0)};top.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,50));top.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,50));dashTotal=DashboardCard(top,0,0,UiLang.T("PATRIMONIO (senza reward)"),18);dashAvailable=DashboardCard(top,1,0,UiLang.T("DISPONIBILI"),18);layout.Controls.Add(top,0,1);
        var cards=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=3,RowCount=1,Margin=new Padding(0)};for(int i=0;i<3;i++)cards.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100f/3));dashDelegated=DashboardCard(cards,0,0,UiLang.T("DELEGATI"),14);dashUnbond=DashboardCard(cards,1,0,UiLang.T("IN SBLOCCO"),14);dashReward=DashboardCard(cards,2,0,UiLang.T("REWARD MATURATE"),13);layout.Controls.Add(cards,0,2);
        dashAllocation=new AllocationStrip{Dock=DockStyle.Fill,Margin=new Padding(4,2,4,2)};layout.Controls.Add(dashAllocation,0,3);
        layout.Controls.Add(L(UiLang.T("Oro: disponibili  •  Verde: delegati  •  Blu: in sblocco. Reward non incluse nel totale."),9,Muted),0,4);
        var shortcuts=new TableLayoutPanel{Dock=DockStyle.Top,Height=46,ColumnCount=4,RowCount=1,Margin=new Padding(0)};for(int i=0;i<4;i++)shortcuts.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,25));shortcuts.Controls.Add(B(UiLang.T("Invia / Ricevi"),delegate{tabs.SelectedTab=send;}),0,0);shortcuts.Controls.Add(B("Staking",delegate{tabs.SelectedTab=stake;}),1,0);shortcuts.Controls.Add(B(UiLang.T("Storico"),delegate{tabs.SelectedTab=history;}),2,0);shortcuts.Controls.Add(B(UiLang.T("Chat P2P"),delegate{tabs.SelectedTab=chat;}),3,0);layout.Controls.Add(shortcuts,0,5);page.Controls.Add(layout);
    }
    private void ClearDashboard(string why){if(dashTotal==null)return;dashTotal.Text=dashAvailable.Text=dashDelegated.Text=dashUnbond.Text=dashReward.Text="—";dashAllocation.SetValues();dashStatus.Text=why;dashboardVerified=DateTime.MinValue;}
    private void ResetDashboard(){dashboardEpoch++;dashboardAttempt=DateTime.MinValue;ClearDashboard(UiLang.T("Profilo cambiato: dati in attesa."));}
    private async Task RefreshDashboardAsync(){
        if(closing||IsDisposed||dashboardPage==null||shellTabs==null||shellTabs.SelectedTab!=dashboardPage)return;
        if(!nodeOnline){ClearDashboard(UiLang.T("Nodo non verificato: patrimonio non disponibile."));dashboardAttempt=DateTime.MinValue;return;}
        if(dashboardVerified!=DateTime.MinValue&&(DateTime.UtcNow-dashboardVerified).TotalSeconds>90)ClearDashboard(UiLang.T("Dati precedenti scaduti; in attesa del prossimo aggiornamento."));
        if(busy||nodeOperation||dashboardReading||(DateTime.UtcNow-dashboardAttempt).TotalSeconds<30)return;
        string a=address.Text.Trim();if(!HasReceiveChecksum(a)){ClearDashboard(UiLang.T("Indirizzo Bech32 non valido."));return;}
        dashboardReading=true;dashboardAttempt=DateTime.UtcNow;long de=dashboardEpoch,ne=nodeEpoch,be=balanceEpoch;
        try{
            var result=await Task.Run(()=>{
                VerifySha(cli,BinarySha);var s=ReadStaking(a);var r=StakeQuery("bank balance "+a+" uaur",s.Height);object b;if(!r.TryGetValue("balance",out b))throw new Exception(UiLang.T("Saldo assente."));decimal liquid=b==null?0:StakeCoin(HistoryObject(b));CheckNetwork();return Tuple.Create(s,liquid);
            });
            if(closing||IsDisposed||de!=dashboardEpoch||ne!=nodeEpoch||be!=balanceEpoch||!nodeOnline||busy||address.Text.Trim()!=a)return;
            var s0=result.Item1;decimal liquid0=result.Item2;dashTotal.Text=Fmt(liquid0+s0.Delegated+s0.Unbonding)+" AUR";dashAvailable.Text=Fmt(liquid0)+" AUR";dashDelegated.Text=Fmt(s0.Delegated)+" AUR";dashUnbond.Text=Fmt(s0.Unbonding)+" AUR";dashReward.Text=StakeRewardFmt(s0.Reward)+" AUR";dashAllocation.SetValues(liquid0,s0.Delegated,s0.Unbonding);dashboardVerified=DateTime.UtcNow;dashStatus.Text=UiLang.T("Snapshot verificato • blocco ")+s0.Height+" • "+DateTime.Now.ToString("HH:mm:ss")+" • refresh ~30 s";
        }catch(Exception ex){if(!closing&&!IsDisposed&&de==dashboardEpoch&&ne==nodeEpoch)ClearDashboard(UiLang.T("Patrimonio non verificato: ")+ex.Message);}
        finally{dashboardReading=false;}
    }
    private void UpdateShellStatus(){if(shellNode==null||closing||IsDisposed)return;shellNode.Text="FULL NODE\r\n"+liveNode;shellNode.ForeColor=nodeOnline?Color.LightGreen:Gold;}
    private int chatBadgeEpoch;

    private Task RefreshChatBadgeAsync(){
        return RefreshChatBadgeAsync(false);
    }

    private async Task RefreshChatBadgeAsync(bool force){
        if(shellChat==null||closing||IsDisposed)return;

        if(!force&&(chatBadgeReading||
            (DateTime.UtcNow-chatBadgeAttempt).TotalSeconds<30))
            return;

        int epoch=++chatBadgeEpoch;
        chatBadgeReading=true;
        chatBadgeAttempt=DateTime.UtcNow;

        shellChat.Text=UiLang.T("CHAT / in verifica");
        shellChat.ForeColor=Gold;

        try{
            bool online=await Task.Run(()=>{
                int pid=ChatListenerPid(false);
                if(pid<=0)return false;

                CheckChatListener();
                return true;
            });

            if(closing||IsDisposed||epoch!=chatBadgeEpoch)return;

            shellChat.Text=(online?
                UiLang.T("CHAT / motore locale OK\r\n"):
                "CHAT / Offline\r\n")
                +DateTime.Now.ToString("HH:mm:ss");

            shellChat.ForeColor=online?Color.LightGreen:Muted;
            shellChat.AccessibleDescription="";
        }
        catch(Exception ex){
            if(!closing&&!IsDisposed&&epoch==chatBadgeEpoch){
                shellChat.Text=UiLang.Pick(
                    "CHAT / verifica fallita\r\n",
                    "CHAT / verification failed\r\n",
                    "CHAT / verificacion fallida\r\n")
                    +DateTime.Now.ToString("HH:mm:ss");

                shellChat.ForeColor=Gold;
                shellChat.AccessibleDescription=ex.Message;
            }
        }
        finally{
            if(epoch==chatBadgeEpoch)
                chatBadgeReading=false;
        }
    }
}
