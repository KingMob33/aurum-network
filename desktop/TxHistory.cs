using System;
using System.Collections.Generic;
using System.Drawing;
using System.Globalization;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using System.Windows.Forms;

internal sealed partial class WalletForm {
    private TabControl historyTabs;
    private TabPage historyPage, historyVerifyPage;
    private readonly DataGridView historyGrid = new DataGridView();
    private readonly TextBox historyHash = new TextBox(), historySearch = new TextBox();
    private readonly Label historyStatus = new Label();
    private readonly ComboBox historyFilter = new ComboBox();
    private readonly CheckBox historyNotify = new CheckBox();
    private NotifyIcon historyTray;
    private Button historyRefresh, historyCopy, historyVerify;
    private bool historyRunning, renderingHistory;
    private DateTime historyAttempt=DateTime.MinValue;
    private const int HistoryLimit=200, HistoryPageSize=50, HistorySeconds=30, TimestampBudget=16;
    private const string FeeCollector="aur17xpfvakm2amg962yls6f84z3kell8c5lkuz6gx";
    private HistoryResult displayedHistory;
    private long? notificationHeight;
    private long notificationEpoch;
    // Accessed only by the single history worker; block timestamps are chain-wide.
    private readonly Dictionary<long,DateTimeOffset> blockTimes=new Dictionary<long,DateTimeOffset>();
    private readonly Dictionary<long,DateTime> missingBlockTimes=new Dictionary<long,DateTime>();
    private sealed class HistoryRow {
        public string Hash;
        public long Height;
        public int Index, Code;
        public decimal In, Out, Fee;
        public DateTimeOffset? Time;
    }
    private sealed class HistoryResult {
        public List<HistoryRow> Rows=new List<HistoryRow>();
        public long Height;
        public bool Limited;
        public int MissingTimes;
    }
    private void BuildHistoryTab(TabControl tabs, TabPage page, TabPage verify) {
        historyTabs=tabs; historyPage=page; historyVerifyPage=verify;
        var layout=new TableLayoutPanel{Dock=DockStyle.Fill,Padding=new Padding(8),BackColor=PanelBg,ColumnCount=1,RowCount=6};
        layout.RowStyles.Add(new RowStyle(SizeType.Absolute,32));
        layout.RowStyles.Add(new RowStyle(SizeType.Absolute,37));
        layout.RowStyles.Add(new RowStyle(SizeType.Absolute,32));
        layout.RowStyles.Add(new RowStyle(SizeType.Percent,100));
        layout.RowStyles.Add(new RowStyle(SizeType.Absolute,33));
        layout.RowStyles.Add(new RowStyle(SizeType.Absolute,43));
        historyStatus.Dock=DockStyle.Fill; historyStatus.ForeColor=Muted; historyStatus.TextAlign=ContentAlignment.MiddleLeft;
        historyStatus.AutoEllipsis=true; historyStatus.Text=UiLang.T("Storico trasferimenti indicizzati: in attesa del nodo.");
        layout.Controls.Add(historyStatus,0,0);
        var tools=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=3,RowCount=1};
        tools.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,140)); tools.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100)); tools.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,145));
        historyFilter.DropDownStyle=ComboBoxStyle.DropDownList; historyFilter.Dock=DockStyle.Fill; historyFilter.Margin=new Padding(4,6,4,4); historyFilter.BackColor=Bg;historyFilter.ForeColor=Fg;
        historyFilter.Items.AddRange(new object[]{UiLang.T("Tutte"),UiLang.T("Ricevute"),UiLang.T("Inviate"),UiLang.T("Fallite")}); historyFilter.SelectedIndex=0;
        tools.Controls.Add(historyFilter,0,0); StyleInput(historySearch);historySearch.MaxLength=64;
        tools.Controls.Add(historySearch,1,0); historyRefresh=B(UiLang.T("Aggiorna storico"),delegate { _=RefreshHistoryAsync(true); });
        actions.Remove(historyRefresh);tools.Controls.Add(historyRefresh,2,0);layout.Controls.Add(tools,0,1);
        var options=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=2,RowCount=1};
        options.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,55));options.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,45));
        options.Controls.Add(L(UiLang.T("Ricerca TXID: digita nel campo sopra"),9,Muted),0,0);
        historyNotify.Text=UiLang.T("Notifiche ricezione AUR");historyNotify.ForeColor=Fg;historyNotify.Dock=DockStyle.Fill;historyNotify.Checked=true;
        options.Controls.Add(historyNotify,1,0);layout.Controls.Add(options,0,2);
        historyNotify.CheckedChanged+=delegate{notificationEpoch++;notificationHeight=null;historyAttempt=DateTime.MinValue;if(!historyNotify.Checked)DisposeHistoryNotifications(); _=RefreshHistoryAsync(false);};
        historyGrid.Dock=DockStyle.Fill; historyGrid.BackgroundColor=Bg; historyGrid.BorderStyle=BorderStyle.FixedSingle;
        historyGrid.ReadOnly=true; historyGrid.AllowUserToAddRows=false; historyGrid.AllowUserToDeleteRows=false;
        historyGrid.AllowUserToResizeRows=false; historyGrid.RowHeadersVisible=false; historyGrid.MultiSelect=false;
        historyGrid.SelectionMode=DataGridViewSelectionMode.FullRowSelect; historyGrid.AutoGenerateColumns=false;
        historyGrid.AutoSizeColumnsMode=DataGridViewAutoSizeColumnsMode.Fill; historyGrid.EnableHeadersVisualStyles=false;
        historyGrid.ColumnHeadersDefaultCellStyle.BackColor=PanelBg; historyGrid.ColumnHeadersDefaultCellStyle.ForeColor=Gold;
        historyGrid.DefaultCellStyle.BackColor=Bg; historyGrid.DefaultCellStyle.ForeColor=Fg;
        historyGrid.DefaultCellStyle.SelectionBackColor=Color.FromArgb(63,54,34); historyGrid.DefaultCellStyle.SelectionForeColor=Fg;
        historyGrid.AlternatingRowsDefaultCellStyle.BackColor=PanelBg; historyGrid.DefaultCellStyle.WrapMode=DataGridViewTriState.False;
        AddHistoryColumn(UiLang.T("Data / ora locale"),155,20);AddHistoryColumn(UiLang.T("Blocco"),64,9);AddHistoryColumn(UiLang.T("Esito"),83,11);
        AddHistoryColumn(UiLang.T("Entrata AUR"),102,15);AddHistoryColumn(UiLang.T("Uscita AUR"),102,15);AddHistoryColumn(UiLang.T("Fee AUR"),96,13);AddHistoryColumn(UiLang.T("TXID (inizio)"),80,12);
        historyGrid.SelectionChanged+=delegate{if(!renderingHistory)SelectHistoryHash();};
        layout.Controls.Add(historyGrid,0,3);
        StyleInput(historyHash); historyHash.ReadOnly=true; historyHash.Font=new Font("Consolas",10); historyHash.MaxLength=64;
        layout.Controls.Add(historyHash,0,4);
        var buttons=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=2,RowCount=1};
        buttons.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,50)); buttons.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,50));
        historyCopy=B(UiLang.T("Copia TXID completo"),delegate{if(ValidHistoryHash(historyHash.Text)){Clipboard.SetText(historyHash.Text);status.Text=UiLang.T("TXID completo copiato.");}});
        historyVerify=B(UiLang.T("Apri verifica on-chain"),delegate{if(!busy&&!nodeOperation&&ValidHistoryHash(historyHash.Text)){hash.Text=historyHash.Text;historyTabs.SelectedTab=historyVerifyPage;VerifyTx();}});
        actions.Remove(historyCopy); actions.Remove(historyVerify); buttons.Controls.Add(historyCopy,0,0);buttons.Controls.Add(historyVerify,1,0);
        layout.Controls.Add(buttons,0,5); page.Controls.Add(layout); SelectHistoryHash();
        historySearch.TextChanged+=delegate{RenderHistory();};historyFilter.SelectedIndexChanged+=delegate{RenderHistory();};
        tabs.SelectedIndexChanged+=delegate{if(tabs.SelectedTab==page){historyAttempt=DateTime.MinValue;_ = RefreshHistoryAsync(false);}};
    }
    private void AddHistoryColumn(string name,int minimum,float weight) {
        historyGrid.Columns.Add(new DataGridViewTextBoxColumn{HeaderText=name,MinimumWidth=minimum,FillWeight=weight,SortMode=DataGridViewColumnSortMode.NotSortable});
    }
    private static bool ValidHistoryHash(string h){return Regex.IsMatch(h??"",@"^[A-Fa-f0-9]{64}$");}
    private void SelectHistoryHash() {
        var row=historyGrid.CurrentRow;var item=row==null?null:row.Tag as HistoryRow;
        historyHash.Text=item==null?"":item.Hash;
        if(historyCopy!=null)historyCopy.Enabled=ValidHistoryHash(historyHash.Text);
        if(historyVerify!=null)historyVerify.Enabled=ValidHistoryHash(historyHash.Text);
    }
    private void ResetHistoryAddress() {
        historyAttempt=DateTime.MinValue;displayedHistory=null;notificationHeight=null;notificationEpoch++;
        historyGrid.Rows.Clear(); SelectHistoryHash();
        historyStatus.Text=UiLang.T("Indirizzo cambiato: in attesa di aggiornamento.");
    }
    private void RenderHistory() {
        if(closing||IsDisposed||displayedHistory==null)return;
        string selected=historyHash.Text,search=historySearch.Text.Trim();int filter=historyFilter.SelectedIndex;
        renderingHistory=true;
        try {
            historyGrid.Rows.Clear();
            foreach(var row in displayedHistory.Rows){
                if(search.Length>0&&row.Hash.IndexOf(search,StringComparison.OrdinalIgnoreCase)<0)continue;
                if(filter==1&&(row.Code!=0||row.In<=0)||filter==2&&(row.Code!=0||row.Out<=0)||filter==3&&row.Code==0)continue;
                int i=historyGrid.Rows.Add(row.Time.HasValue?row.Time.Value.ToLocalTime().ToString("dd/MM/yy HH:mm:ss",CultureInfo.InvariantCulture):"—",row.Height.ToString(CultureInfo.InvariantCulture),row.Code==0?UiLang.T("Confermata"):UiLang.T("Fallita (")+row.Code+")",row.In>0?"+"+Fmt(row.In):"—",row.Out>0?"−"+Fmt(row.Out):"—",row.Fee>0?Fmt(row.Fee):"—",row.Hash.Substring(0,12)+"…");
                var gr=historyGrid.Rows[i];gr.Tag=row;gr.Cells[6].ToolTipText=row.Hash;gr.Cells[3].Style.ForeColor=Color.LightGreen;gr.Cells[4].Style.ForeColor=Color.LightCoral;
                if(row.Code!=0)gr.Cells[2].Style.ForeColor=Color.LightCoral;
                foreach(DataGridViewCell cell in gr.Cells)if(cell.ToolTipText=="")cell.ToolTipText=Convert.ToString(cell.Value,CultureInfo.InvariantCulture);
                if(row.Hash==selected)historyGrid.CurrentCell=gr.Cells[0];
            }
        }finally{renderingHistory=false;SelectHistoryHash();}
    }
    private void DisposeHistoryNotifications() {if(historyTray!=null){historyTray.Visible=false;historyTray.Dispose();historyTray=null;}}
    private void NotifyIncoming(HistoryResult result,long epoch) {
        if(!historyNotify.Checked||epoch!=notificationEpoch)return;
        long? prior=notificationHeight;notificationHeight=result.Height;
        if(!prior.HasValue||result.Height<=prior.Value)return;
        int count=0;decimal incoming=0;
        foreach(var row in result.Rows)if(row.Height>prior.Value&&row.Code==0&&row.In>row.Out){count++;incoming+=row.In-row.Out;}
        if(count==0)return;
        string text=count+UiLang.T(" nuova/e entrata/e indicizzata/e: +")+Fmt(incoming)+" AUR (testnet).";
        if(result.Limited)text+=UiLang.T(" Verifica eventuali altre transazioni nello storico.");
        if(!busy)status.Text=text;
        try{
            if(historyTray==null)historyTray=new NotifyIcon{Icon=SystemIcons.Information,Text="AURUM Desktop - Testnet"};
            historyTray.Visible=true;historyTray.ShowBalloonTip(6000,UiLang.T("AURUM — Ricezione confermata"),text,ToolTipIcon.Info);
        }catch{/* Windows may suppress notifications; never fail history reads. */}
    }
    private static object[] HistoryArray(Dictionary<string,object> d,string key,bool optional=false) {
        object v;if(!d.TryGetValue(key,out v)||v==null){if(optional)return new object[0];throw new Exception(UiLang.T("Campo storico mancante: ")+key);}
        var a=v as object[];if(a==null)throw new Exception(UiLang.T("Formato storico non valido: ")+key);return a;
    }
    private static Dictionary<string,object> HistoryObject(object v) {
        var d=v as Dictionary<string,object>;if(d==null)throw new Exception(UiLang.T("Evento storico non valido."));return d;
    }
    private static string HistoryAttr(Dictionary<string,object> e,string key) {
        foreach(var obj in HistoryArray(e,"attributes")) {var a=HistoryObject(obj);if(S(a,"key")==key)return S(a,"value");}
        return "";
    }
    private static decimal HistoryCoins(string coins) {
        decimal sum=0;
        if(String.IsNullOrEmpty(coins))return sum;
        foreach(string coin in coins.Split(',')) {
            var m=Regex.Match(coin.Trim(),@"^(\d+)uaur$");
            if(m.Success)sum+=Decimal.Parse(m.Groups[1].Value,NumberStyles.None,CultureInfo.InvariantCulture);
        }
        return sum;
    }
    private static HistoryRow ParseHistoryRow(Dictionary<string,object> tx,string account,long maxHeight) {
        string h=S(tx,"hash");long height;int idx,code;
        var result=D(tx,"tx_result");
        if(!ValidHistoryHash(h)||!Int64.TryParse(S(tx,"height"),out height)||height<=0||height>maxHeight||
           !Int32.TryParse(S(tx,"index"),out idx)||idx<0||!Int32.TryParse(S(result,"code"),out code)||code<0)
            throw new Exception(UiLang.T("Risposta transazione non valida."));
        var row=new HistoryRow{Hash=h.ToUpperInvariant(),Height=height,Index=idx,Code=code};
        var events=HistoryArray(result,"events");
        string payer="";decimal fee=0;
        foreach(var obj in events){var e=HistoryObject(obj);if(S(e,"type")!="tx")continue;var p=HistoryAttr(e,"fee_payer");if(p!=""){payer=p;fee=HistoryCoins(HistoryAttr(e,"fee"));break;}}
        if(payer==account)row.Fee=fee;
        bool feeSkipped=false, matched=false;
        foreach(var obj in events){var e=HistoryObject(obj);if(S(e,"type")!="transfer")continue;
            string sender=HistoryAttr(e,"sender"),recipient=HistoryAttr(e,"recipient");
            if(sender!=account&&recipient!=account)continue;
            matched=true;decimal n=HistoryCoins(HistoryAttr(e,"amount"));
            // Fee collector transfer is an ante-handler event, not a user payment.
            if(!feeSkipped&&fee>0&&sender==payer&&recipient==FeeCollector&&n==fee&&HistoryAttr(e,"msg_index")=="") {feeSkipped=true;continue;}
            if(code!=0)continue; // failed message transfers did not commit
            if(recipient==account)row.In+=n;
            if(sender==account)row.Out+=n;
        }
        if(!matched)throw new Exception(UiLang.T("Indice eventi non coerente con l'indirizzo richiesto."));
        return row;
    }

    private HistoryResult ReadHistory(string account,bool withTimes) {
        long height;if(!Int64.TryParse(CheckNetwork(),out height)||height<=0)throw new Exception(UiLang.T("Altezza nodo non valida."));
        var result=new HistoryResult{Height=height};
        var seen=new Dictionary<string,HistoryRow>(StringComparer.OrdinalIgnoreCase);
        foreach(string field in new[]{"transfer.sender","transfer.recipient"}) {
            string query=field+"='"+account+"' AND tx.height <= "+height.ToString(CultureInfo.InvariantCulture);
            long expected=-1;
            for(int page=1;page<=HistoryLimit/HistoryPageSize;page++){
                string path="/tx_search?query="+Uri.EscapeDataString("\""+query+"\"")+"&prove=false&page="+page.ToString(CultureInfo.InvariantCulture)+"&per_page="+HistoryPageSize.ToString(CultureInfo.InvariantCulture)+"&order_by=%22desc%22";
                var response=Get(path);long count;
                if(!Int64.TryParse(S(response,"total_count"),out count)||count<0||(expected>=0&&count!=expected))throw new Exception(UiLang.T("Indice transazioni variato o non valido."));
                expected=count;
                var items=HistoryArray(response,"txs",count==0);
                if(items.Length!=Math.Min(Math.Max(0L,count-(page-1L)*HistoryPageSize),(long)HistoryPageSize))throw new Exception(UiLang.T("Risposta indice incompleta."));
                if(count>HistoryLimit)result.Limited=true;
                foreach(var item in items){var row=ParseHistoryRow(HistoryObject(item),account,height);if(!seen.ContainsKey(row.Hash))seen.Add(row.Hash,row);}
                if(count<=page*(long)HistoryPageSize)break;
            }
        }
        result.Rows.AddRange(seen.Values);
        result.Rows.Sort(delegate(HistoryRow a,HistoryRow b){int n=b.Height.CompareTo(a.Height);return n!=0?n:b.Index.CompareTo(a.Index);});
        if(blockTimes.Count>4096)blockTimes.Clear();if(missingBlockTimes.Count>4096)missingBlockTimes.Clear();
        int budget=withTimes?TimestampBudget:0;
        foreach(var row in result.Rows){
            DateTimeOffset time;DateTime retry;
            if(blockTimes.TryGetValue(row.Height,out time)){row.Time=time;continue;}
            if(budget>0&&(!missingBlockTimes.TryGetValue(row.Height,out retry)||retry<=DateTime.UtcNow)){
                budget--;
                try{
                    var header=D(D(Get("/block?height="+row.Height.ToString(CultureInfo.InvariantCulture)),"block"),"header");
                    if(S(header,"chain_id")!=Chain||S(header,"height")!=row.Height.ToString(CultureInfo.InvariantCulture)||!TryBlockTime(S(header,"time"),out time))throw new Exception(UiLang.T("Timestamp non verificabile."));
                    blockTimes[row.Height]=time;missingBlockTimes.Remove(row.Height);row.Time=time;continue;
                }catch{missingBlockTimes[row.Height]=DateTime.UtcNow.AddMinutes(5);budget=0;}
            }
            result.MissingTimes++;
        }
        CheckNetwork(); // don't present an unverified endpoint as live history
        return result;
    }
    private async Task RefreshHistoryAsync(bool force) {
        if(closing||historyPage==null)return;
        bool visible=historyTabs.SelectedTab==historyPage;
        if(!visible&&!historyNotify.Checked)return;
        if(!nodeOnline){historyStatus.Text=UiLang.T("Nodo non verificato: eventuale storico precedente non aggiornato.");return;}
        if(historyRunning||busy||nodeOperation)return;
        string account=address.Text.Trim();if(!IsAddress(account)){historyStatus.Text=UiLang.T("Inserisci un indirizzo AUR valido.");return;}
        if(!force&&(DateTime.UtcNow-historyAttempt).TotalSeconds<HistorySeconds)return;
        historyRunning=true;historyAttempt=DateTime.UtcNow;long epoch=balanceEpoch,notifyEpoch=notificationEpoch;
        historyRefresh.Enabled=false;historyStatus.Text=UiLang.T("Lettura indice locale...");
        try {
            var result=await Task.Run(()=>ReadHistory(account,visible));
            if(closing||IsDisposed||busy||nodeOperation||!nodeOnline||epoch!=balanceEpoch||address.Text.Trim()!=account)return;
            displayedHistory=result;RenderHistory();NotifyIncoming(result,notifyEpoch);
            historyStatus.Text=result.Rows.Count+UiLang.T(" tx | blocco ")+result.Height+" | "+DateTime.Now.ToString("HH:mm:ss")+(result.Limited?UiLang.T(" | limite 200/direzione"):"")+(result.MissingTimes>0?UiLang.T(" | date da caricare: ")+result.MissingTimes:"");
        } catch(Exception ex){if(!closing&&!IsDisposed&&epoch==balanceEpoch&&address.Text.Trim()==account){historyStatus.Text=UiLang.T("Storico non aggiornato (indice/RPC): ")+ex.Message;}}
        finally {historyRunning=false;if(!closing&&!IsDisposed){historyRefresh.Enabled=true;if(historyStatus.Text==UiLang.T("Lettura indice locale..."))historyStatus.Text=UiLang.T("Lettura interrotta: prossimo aggiornamento.");}}
    }
}
