using System;
using System.Collections.Generic;
using System.Drawing;
using System.Globalization;
using System.IO;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using System.Windows.Forms;

internal sealed partial class WalletForm {
    private TabControl economicsTabs;
    private TabPage economicsPage;
    private readonly Label economicsStatus=new Label(), economicsShare=new Label();
    private readonly TextBox economicsDetails=new TextBox();
    private readonly AllocationStrip economicsBar=new AllocationStrip();
    private readonly ConsensusBars economicsChart=new ConsensusBars();
    private readonly Label[] economicsValues=new Label[8];
    private bool economicsReading;
    private DateTime economicsAttempt=DateTime.MinValue;
    private sealed class EconomicsSnapshot {
        public string Height, Details;
        public decimal Initial, Supply, Bonded, NotBonded, Community, Inflation, Tax;
        public int Validators;
        public List<Tuple<string,decimal>> Powers;
    }
    private static decimal EconomicsSupply(Dictionary<string,object> data,string field){
        decimal value=0;bool seen=false;
        foreach(var item in HistoryArray(data,field)){
            var coin=HistoryObject(item);if(S(coin,"denom")!="uaur")continue;
            if(seen)throw new Exception(UiLang.T("Supply uaur duplicata."));seen=true;value=StakeCoin(coin);
        }
        if(!seen)throw new Exception(UiLang.T("Supply uaur assente."));return value;
    }
    private EconomicsSnapshot ReadEconomics(){
        string h=CheckNetwork();
        if(!Regex.IsMatch(h,@"^[1-9][0-9]*$"))throw new Exception(UiLang.T("Altezza non valida."));
        string genesis=Path.Combine(nodeHome,"config","genesis.json");
        VerifySha(genesis,GenesisSha);VerifySha(cli,BinarySha);
        var g=Parse(File.ReadAllText(genesis));
        if(S(g,"chain_id")!=Chain)throw new Exception(UiLang.T("Genesis: chain inattesa."));
        var snapshot=new EconomicsSnapshot{Height=h,Initial=EconomicsSupply(D(D(g,"app_state"),"bank"),"supply")};
        var supply=StakeQuery("bank total",h);RequireCompleteStakePage(supply);snapshot.Supply=EconomicsSupply(supply,"supply");
        var pool=D(StakeQuery("staking pool",h),"pool");snapshot.Bonded=StakeNumber(S(pool,"bonded_tokens"));snapshot.NotBonded=StakeNumber(S(pool,"not_bonded_tokens"));
        if(snapshot.Supply<=0||snapshot.Bonded+snapshot.NotBonded>snapshot.Supply)throw new Exception(UiLang.T("Supply e pool staking incoerenti."));
        snapshot.Community=StakeCoins(StakeQuery("distribution community-pool",h),"pool");
        snapshot.Inflation=StakeNumber(S(StakeQuery("mint inflation",h),"inflation"),true);
        snapshot.Tax=StakeNumber(S(D(StakeQuery("distribution params",h),"params"),"community_tax"),true);
        if(snapshot.Tax>1||snapshot.Community>snapshot.Supply)throw new Exception(UiLang.T("Parametri distribuzione incoerenti."));
        var consensus=Get("/validators?height="+h+"&per_page=100");
        if(S(consensus,"block_height")!=h)throw new Exception(UiLang.T("Altezza set consenso inattesa."));
        var rows=HistoryArray(consensus,"validators");int count;
        if(!Int32.TryParse(S(consensus,"total"),out count)||count!=rows.Length||count<1)throw new Exception(UiLang.T("Set consenso incompleto."));
        snapshot.Validators=count;decimal power=0;var powers=new List<Tuple<string,decimal>>();var seen=new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        foreach(var item in rows){var v=HistoryObject(item);string a=S(v,"address");if(!Regex.IsMatch(a,@"^[a-fA-F0-9]{40}$")||!seen.Add(a))throw new Exception(UiLang.T("Identita consenso non valida."));decimal p=StakeNumber(S(v,"voting_power"));power+=p;powers.Add(Tuple.Create(a,p));}
        if(power<=0)throw new Exception(UiLang.T("Voting power assente."));snapshot.Powers=powers;
        var text=new StringBuilder();text.AppendLine(UiLang.T("CONSENSO — voting power al blocco ")+h);text.AppendLine(UiLang.T("Indirizzo di consenso (non valoper) | power | quota"));
        foreach(var v in powers)text.AppendLine(v.Item1+" | "+v.Item2.ToString("0",CultureInfo.InvariantCulture)+" | "+(100*v.Item2/power).ToString("0.0000",CultureInfo.InvariantCulture)+"%");
        text.AppendLine();text.AppendLine(UiLang.T("Community tax: ")+(snapshot.Tax*100).ToString("0.########",CultureInfo.InvariantCulture)+"%");
        text.AppendLine(UiLang.T("Pool staking non bonded: ")+Fmt(snapshot.NotBonded)+UiLang.T(" AUR (non coincide necessariamente con gli sblocchi)."));
        text.AppendLine(UiLang.T("Target progettuali: cap 1'000'000 AUR; burn fee 25%. Non attestati da queste query."));
        text.AppendLine(UiLang.T("Differenza genesis - supply = riduzione netta; non e' un contatore del burn fee."));
        text.AppendLine(UiLang.T("Burn cumulativo e commissioni cumulative: non disponibili / non verificati."));
        text.AppendLine(UiLang.T("La community pool puo includere frazioni di uaur; valore mostrato per difetto a 8 decimali AUR."));
        text.AppendLine(UiLang.T("Supply non bonded non equivale a supply circolante; quote consenso non identificano operatori indipendenti."));
        snapshot.Details=text.ToString();CheckNetwork();return snapshot;
    }
    private void BuildEconomicsTab(TabControl tabs,TabPage page){
        economicsTabs=tabs;economicsPage=page;
        var outer=new TableLayoutPanel{Dock=DockStyle.Fill,Padding=new Padding(8),ColumnCount=1,RowCount=5,BackColor=PanelBg};
        outer.RowStyles.Add(new RowStyle(SizeType.Absolute,40));outer.RowStyles.Add(new RowStyle(SizeType.Absolute,184));outer.RowStyles.Add(new RowStyle(SizeType.Absolute,28));outer.RowStyles.Add(new RowStyle(SizeType.Absolute,22));outer.RowStyles.Add(new RowStyle(SizeType.Percent,100));
        var top=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=2,RowCount=1};top.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100));top.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,170));
        economicsStatus.Dock=DockStyle.Fill;economicsStatus.ForeColor=Muted;economicsStatus.TextAlign=ContentAlignment.MiddleLeft;economicsStatus.Text=UiLang.T("Tokenomics TESTNET: in attesa del nodo.");top.Controls.Add(economicsStatus,0,0);top.Controls.Add(B(UiLang.T("Aggiorna tokenomics"),delegate{_=RefreshEconomicsAsync(true);}),1,0);outer.Controls.Add(top,0,0);
        var cards=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=2,RowCount=4};cards.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,50));cards.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,50));for(int i=0;i<4;i++)cards.RowStyles.Add(new RowStyle(SizeType.Percent,25));
        string[] labels={UiLang.T("Supply genesis (verificata)"),UiLang.T("Supply attuale"),UiLang.T("Riduzione netta dal genesis"),UiLang.T("Inflazione effettiva"),UiLang.T("Stake bonded"),UiLang.T("Community pool"),UiLang.T("Validatori di consenso"),UiLang.T("Burn fee (previsto, non verificato)")};
        for(int i=0;i<labels.Length;i++){var card=new TableLayoutPanel{Dock=DockStyle.Fill,BackColor=Bg,ColumnCount=1,RowCount=2,Margin=new Padding(3),Padding=new Padding(6,1,6,1)};card.RowStyles.Add(new RowStyle(SizeType.Absolute,17));card.RowStyles.Add(new RowStyle(SizeType.Percent,100));card.Controls.Add(L(labels[i],9,Muted),0,0);economicsValues[i]=L("—",13,Gold);card.Controls.Add(economicsValues[i],0,1);cards.Controls.Add(card,i%2,i/2);}
        outer.Controls.Add(cards,0,1);economicsShare.Dock=DockStyle.Fill;economicsShare.ForeColor=Fg;economicsShare.TextAlign=ContentAlignment.MiddleLeft;outer.Controls.Add(economicsShare,0,2);economicsBar.Dock=DockStyle.Fill;outer.Controls.Add(economicsBar,0,3);StyleOutput(economicsDetails);var bottom=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=2,RowCount=1,Margin=new Padding(0)};bottom.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,34));bottom.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,66));economicsChart.Dock=DockStyle.Fill;economicsChart.Margin=new Padding(4);bottom.Controls.Add(economicsChart,0,0);bottom.Controls.Add(economicsDetails,1,0);outer.Controls.Add(bottom,0,4);page.Controls.Add(outer);
        tabs.SelectedIndexChanged+=delegate{if(tabs.SelectedTab==page){economicsAttempt=DateTime.MinValue;_=RefreshEconomicsAsync(false);}};
    }
    private void ClearEconomics(string message){foreach(var l in economicsValues)l.Text="—";economicsShare.Text=UiLang.T("Quota in staking non verificata");economicsBar.SetValues();economicsChart.SetPowers(null);economicsDetails.Clear();economicsStatus.Text=message;}
    private void RenderEconomics(EconomicsSnapshot s){
        economicsValues[0].Text=Fmt(s.Initial)+" AUR";economicsValues[1].Text=Fmt(s.Supply)+" AUR";economicsValues[2].Text=Fmt(s.Initial-s.Supply)+" AUR";economicsValues[3].Text=(100*s.Inflation).ToString("0.########",CultureInfo.InvariantCulture)+"%";economicsValues[4].Text=Fmt(s.Bonded)+" AUR";economicsValues[5].Text=Fmt(Decimal.Truncate(s.Community))+" AUR";economicsValues[6].Text=s.Validators.ToString(CultureInfo.InvariantCulture);economicsValues[7].Text="25% (target)";
        decimal pct=s.Bonded/s.Supply*100;economicsShare.Text=UiLang.T("Quota bonded: ")+pct.ToString("0.0000",CultureInfo.InvariantCulture)+UiLang.T("% della supply totale");economicsBar.SetValues(s.Bonded,0,s.Supply-s.Bonded);economicsChart.SetPowers(s.Powers);economicsDetails.Text=s.Details;economicsStatus.Text=UiLang.T("Blocco ")+s.Height+" | "+DateTime.Now.ToString("HH:mm:ss")+" | refresh ~30 s";
    }
    private async Task RefreshEconomicsAsync(bool force){
        if(closing||IsDisposed||economicsPage==null||economicsTabs.SelectedTab!=economicsPage)return;
        if(!nodeOnline){ClearEconomics(UiLang.T("Nodo non verificato: dati tokenomics non disponibili."));economicsAttempt=DateTime.MinValue;return;}
        if(busy||nodeOperation||economicsReading||(!force&&(DateTime.UtcNow-economicsAttempt).TotalSeconds<30))return;
        economicsReading=true;economicsAttempt=DateTime.UtcNow;long epoch=nodeEpoch;economicsStatus.Text=UiLang.T("Lettura tokenomics in corso...");
        try{var s=await Task.Run(()=>ReadEconomics());if(!closing&&!IsDisposed&&nodeOnline&&epoch==nodeEpoch)RenderEconomics(s);}
        catch(Exception ex){if(!closing&&!IsDisposed&&epoch==nodeEpoch)ClearEconomics(UiLang.T("Tokenomics non verificata: ")+ex.Message);}
        finally{economicsReading=false;}
    }
}
