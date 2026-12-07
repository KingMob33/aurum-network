using System;
using System.Collections.Generic;
using System.Drawing;
using System.Globalization;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using System.Windows.Forms;

internal sealed partial class WalletForm {
    private TabControl stakingTabs;
    private TabPage stakingPage, stakingVerifyPage;
    private readonly DataGridView stakingGrid=new DataGridView();
    private readonly Label stakingStatus=new Label(), stakingSummary=new Label();
    private readonly TextBox stakingPositions=new TextBox(), stakingHash=new TextBox();
    private bool stakingReading;
    private long stakingEpoch;
    private DateTime stakingAttempt=DateTime.MinValue;
    private StakingSnapshot stakingSnapshot;
    private const int StakingGas=400000;
    private sealed class StakingValidator {
        public string Address, Name, State;
        public bool Jailed;
        public decimal Tokens, Commission, Delegated, Reward;
        public bool Eligible { get { return !Jailed && State=="BOND_STATUS_BONDED"; } }
        public override string ToString(){ return Name+" | "+Address; }
    }
    private sealed class StakingSnapshot {
        public string Address, Height, UnbondTime;
        public List<StakingValidator> Validators=new List<StakingValidator>();
        public Dictionary<string,decimal> Delegations=new Dictionary<string,decimal>(StringComparer.Ordinal);
        public Dictionary<string,decimal> Rewards=new Dictionary<string,decimal>(StringComparer.Ordinal);
        public decimal Delegated, Reward, Unbonding;
        public int MaxValidators;
        public string Positions;
    }
    private static bool ValidValoper(string a){
        if(a==null||!Regex.IsMatch(a,@"^aurvaloper1[qpzry9x8gf2tvdw0s3jn54khce6mua7l]{38}$"))return false;
        const string hrp="aurvaloper", alphabet="qpzry9x8gf2tvdw0s3jn54khce6mua7l";
        uint chk=1;foreach(char c in hrp)chk=Bech32Step(chk,c>>5);chk=Bech32Step(chk,0);foreach(char c in hrp)chk=Bech32Step(chk,c&31);
        foreach(char c in a.Substring(hrp.Length+1))chk=Bech32Step(chk,alphabet.IndexOf(c));return chk==1;
    }
    private static decimal StakeNumber(string text,bool fraction=false){
        decimal n; if(!Regex.IsMatch(text??"",fraction?@"^[0-9]+(\.[0-9]{1,18})?$":@"^[0-9]+$")||!Decimal.TryParse(text,fraction?NumberStyles.AllowDecimalPoint:NumberStyles.None,CultureInfo.InvariantCulture,out n)||n<0)throw new Exception(UiLang.T("Importo staking non valido nella risposta."));return n;
    }
    private static decimal StakeCoin(Dictionary<string,object> coin,bool fraction=false){if(S(coin,"denom")!="uaur")throw new Exception(UiLang.T("Denominazione staking inattesa."));return StakeNumber(S(coin,"amount"),fraction);}
    private static decimal StakeCoins(Dictionary<string,object> container,string field){decimal total=0;foreach(var item in HistoryArray(container,field,true)){if(item is string){var m=Regex.Match((string)item,@"^([0-9]+(?:\.[0-9]{1,18})?)uaur$");if(!m.Success)throw new Exception(UiLang.T("Formato ricompensa non valido."));total+=StakeNumber(m.Groups[1].Value,true);}else{var coin=HistoryObject(item);if(S(coin,"denom")=="uaur")total+=StakeCoin(coin,true);}}return total;}
    private static void RequireCompleteStakePage(Dictionary<string,object> d){object p;if(d.TryGetValue("pagination",out p)&&p!=null&&S(HistoryObject(p),"next_key")!="")throw new Exception(UiLang.T("Lista staking paginata oltre il limite: nessuna operazione autorizzata su dati incompleti."));}
    private static string StakeState(StakingValidator v){return v.Jailed?"Jailed":v.State=="BOND_STATUS_BONDED"?UiLang.T("Attivo"):v.State=="BOND_STATUS_UNBONDING"?UiLang.T("In sblocco"):v.State=="BOND_STATUS_UNBONDED"?UiLang.T("Non attivo"):v.State;}
    private static string StakeRewardFmt(decimal u){return u>0 && u<1 ? "<0.00000001" : Fmt(Decimal.Truncate(u));}
    private static string StakeWhen(string value){
        DateTimeOffset t;if(!TryBlockTime(value,out t))return UiLang.T("Non disponibile");
        var left=t-DateTimeOffset.UtcNow;
        return t.ToLocalTime().ToString("dd/MM/yyyy HH:mm:ss",CultureInfo.InvariantCulture)+(left.TotalSeconds>0?" (~"+left.Days+"g "+left.Hours+"h "+left.Minutes+"m)":UiLang.T(" (in attesa elaborazione del nodo)"));
    }
    private Dictionary<string,object> StakeQuery(string command,string height,bool paged=false){
        if(!Regex.IsMatch(height,@"^[1-9][0-9]*$"))throw new Exception(UiLang.T("Altezza staking non valida."));
        return Parse(RunCli("query "+command+" --node "+Rpc+" --height "+height+" --output json"));
    }
    private StakingSnapshot ReadStaking(string a){
        if(!HasReceiveChecksum(a))throw new Exception(UiLang.T("Indirizzo account Bech32 non valido."));
        var result=new StakingSnapshot{Address=a,Height=CheckNetwork()};
        var parameters=D(StakeQuery("staking params",result.Height),"params");
        if(S(parameters,"bond_denom")!="uaur")throw new Exception(UiLang.T("Bond denom non corrispondente."));
        result.UnbondTime=S(parameters,"unbonding_time"); if(result.UnbondTime=="")throw new Exception(UiLang.T("Periodo di sblocco assente."));
        var duration=Regex.Match(result.UnbondTime,@"^([0-9]+)h0m0s$");long hours;if(duration.Success&&Int64.TryParse(duration.Groups[1].Value,out hours)&&hours>0&&hours%24==0)result.UnbondTime=(hours/24).ToString(CultureInfo.InvariantCulture)+UiLang.T(" giorni (")+result.UnbondTime+")";
        if(!Int32.TryParse(S(parameters,"max_validators"),out result.MaxValidators)||result.MaxValidators<1)throw new Exception(UiLang.T("Parametro max_validators non valido."));
        var vals=StakeQuery("staking validators",result.Height,true);RequireCompleteStakePage(vals);
        var seen=new HashSet<string>(StringComparer.Ordinal);
        foreach(var item in HistoryArray(vals,"validators",true)){
            var v=HistoryObject(item);var op=S(v,"operator_address");if(!ValidValoper(op)||!seen.Add(op))throw new Exception(UiLang.T("Identita validatore non valida o duplicata."));
            var state=S(v,"status");if(state!="BOND_STATUS_BONDED"&&state!="BOND_STATUS_UNBONDED"&&state!="BOND_STATUS_UNBONDING")throw new Exception(UiLang.T("Stato validatore non riconosciuto."));
            string jailed=S(v,"jailed");if(jailed!=""&&!String.Equals(jailed,"true",StringComparison.OrdinalIgnoreCase)&&!String.Equals(jailed,"false",StringComparison.OrdinalIgnoreCase))throw new Exception(UiLang.T("Stato jailed non valido."));
            var commission=StakeNumber(S(D(D(v,"commission"),"commission_rates"),"rate"),true);if(commission>1)throw new Exception(UiLang.T("Commissione non valida."));
            string name=S(D(v,"description"),"moniker");if(name.Length==0)name=op;
            result.Validators.Add(new StakingValidator{Address=op,Name=name,State=state,Jailed=String.Equals(jailed,"true",StringComparison.OrdinalIgnoreCase),Tokens=StakeNumber(S(v,"tokens")),Commission=commission});
        }
        var delegations=StakeQuery("staking delegations "+a,result.Height,true);RequireCompleteStakePage(delegations);
        var positions=new StringBuilder();positions.AppendLine(UiLang.T("Wallet: ")+a);positions.AppendLine(UiLang.T("Snapshot blocco ")+result.Height+UiLang.T(" • periodo sblocco configurato: ")+result.UnbondTime);positions.AppendLine();positions.AppendLine(UiLang.T("DELEGHE ATTIVE / NON ATTIVE"));
        foreach(var item in HistoryArray(delegations,"delegation_responses",true)){
            var entry=HistoryObject(item);var d=D(entry,"delegation");string op=S(d,"validator_address");
            if(S(d,"delegator_address")!=a||!ValidValoper(op)||result.Delegations.ContainsKey(op))throw new Exception(UiLang.T("Delega non corrispondente al wallet."));
            decimal n=StakeCoin(D(entry,"balance"));result.Delegations.Add(op,n);result.Delegated+=n;
            positions.AppendLine(op+" | "+Fmt(n)+" AUR");
        }
        if(result.Delegations.Count==0)positions.AppendLine(UiLang.T("Nessuna delega restituita dal nodo."));
        var rewards=StakeQuery("distribution rewards "+a,result.Height);
        foreach(var item in HistoryArray(rewards,"rewards",true)){
            var reward=HistoryObject(item);string op=S(reward,"validator_address");if(!ValidValoper(op)||result.Rewards.ContainsKey(op))throw new Exception(UiLang.T("Ricompensa non valida o duplicata."));
            result.Rewards.Add(op,StakeCoins(reward,"reward"));
        }
        result.Reward=StakeCoins(rewards,"total");
        positions.AppendLine();positions.AppendLine(UiLang.T("RICOMPENSE (uaur arrotondati per difetto)"));
        foreach(var kv in result.Rewards)positions.AppendLine(kv.Key+" | "+StakeRewardFmt(kv.Value)+" AUR");
        if(result.Rewards.Count==0)positions.AppendLine(UiLang.T("Nessuna ricompensa restituita dal nodo."));
        var unbond=StakeQuery("staking unbonding-delegations "+a,result.Height,true);RequireCompleteStakePage(unbond);
        positions.AppendLine();positions.AppendLine(UiLang.T("IN SBLOCCO (saldo residuo; orario locale stimato)"));int entries=0;
        foreach(var item in HistoryArray(unbond,"unbonding_responses",true)){
            var u=HistoryObject(item);string op=S(u,"validator_address");if(!ValidValoper(op)||S(u,"delegator_address")!=a)throw new Exception(UiLang.T("Sblocco non corrispondente al wallet."));
            foreach(var x in HistoryArray(u,"entries",true)){
                var e=HistoryObject(x);decimal n=StakeNumber(S(e,"balance"));result.Unbonding+=n;entries++;
                positions.AppendLine(op+" | "+Fmt(n)+" AUR | "+StakeWhen(S(e,"completion_time")));
            }
        }
        if(entries==0)positions.AppendLine(UiLang.T("Nessuno sblocco in corso restituito dal nodo."));
        foreach(var v in result.Validators){decimal n;if(result.Delegations.TryGetValue(v.Address,out n))v.Delegated=n;if(result.Rewards.TryGetValue(v.Address,out n))v.Reward=n;}
        result.Positions=positions.ToString();CheckNetwork();return result;
    }
    private void BuildStakingTab(TabControl tabs,TabPage page,TabPage verify){
        stakingTabs=tabs;stakingPage=page;stakingVerifyPage=verify;
        var layout=new TableLayoutPanel{Dock=DockStyle.Fill,Padding=new Padding(8),ColumnCount=1,RowCount=6,BackColor=PanelBg};
        layout.RowStyles.Add(new RowStyle(SizeType.Absolute,34));layout.RowStyles.Add(new RowStyle(SizeType.Absolute,46));layout.RowStyles.Add(new RowStyle(SizeType.Percent,100));layout.RowStyles.Add(new RowStyle(SizeType.Absolute,43));layout.RowStyles.Add(new RowStyle(SizeType.Absolute,32));layout.RowStyles.Add(new RowStyle(SizeType.Absolute,42));
        var top=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=2,RowCount=1};top.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100));top.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute,155));
        stakingStatus.Dock=DockStyle.Fill;stakingStatus.ForeColor=Muted;stakingStatus.TextAlign=ContentAlignment.MiddleLeft;stakingStatus.AutoEllipsis=true;stakingStatus.Text=UiLang.T("Staking TESTNET: in attesa del nodo.");top.Controls.Add(stakingStatus,0,0);
        top.Controls.Add(B(UiLang.T("Aggiorna staking"),delegate{_=RefreshStakingAsync(true);}),1,0);layout.Controls.Add(top,0,0);
        stakingSummary.Dock=DockStyle.Fill;stakingSummary.ForeColor=Gold;stakingSummary.TextAlign=ContentAlignment.MiddleLeft;stakingSummary.Text=UiLang.T("Delegati: — | Ricompense: — | In sblocco: —");layout.Controls.Add(stakingSummary,0,1);
        var inner=new TabControl{Dock=DockStyle.Fill,DrawMode=TabDrawMode.OwnerDrawFixed};inner.DrawItem+=delegate(object sender,DrawItemEventArgs e){if(e.Index<0||e.Index>=inner.TabPages.Count)return;bool chosen=e.Index==inner.SelectedIndex;using(var brush=new SolidBrush(chosen?Gold:Bg))e.Graphics.FillRectangle(brush,e.Bounds);TextRenderer.DrawText(e.Graphics,inner.TabPages[e.Index].Text,inner.Font,e.Bounds,chosen?Bg:Fg,TextFormatFlags.HorizontalCenter|TextFormatFlags.VerticalCenter);};var valTab=Tab(UiLang.T("Validatori e deleghe"));var posTab=Tab(UiLang.T("Posizioni e sblocchi"));inner.TabPages.AddRange(new[]{valTab,posTab});
        stakingGrid.Dock=DockStyle.Fill;stakingGrid.BackgroundColor=Bg;stakingGrid.BorderStyle=BorderStyle.FixedSingle;stakingGrid.ReadOnly=true;stakingGrid.AllowUserToAddRows=false;stakingGrid.AllowUserToDeleteRows=false;stakingGrid.AllowUserToResizeRows=false;stakingGrid.RowHeadersVisible=false;stakingGrid.MultiSelect=false;stakingGrid.SelectionMode=DataGridViewSelectionMode.FullRowSelect;stakingGrid.AutoSizeColumnsMode=DataGridViewAutoSizeColumnsMode.Fill;stakingGrid.EnableHeadersVisualStyles=false;
        stakingGrid.ColumnHeadersDefaultCellStyle.BackColor=PanelBg;stakingGrid.ColumnHeadersDefaultCellStyle.ForeColor=Gold;stakingGrid.DefaultCellStyle.BackColor=Bg;stakingGrid.DefaultCellStyle.ForeColor=Fg;stakingGrid.DefaultCellStyle.SelectionBackColor=Color.FromArgb(63,54,34);stakingGrid.DefaultCellStyle.SelectionForeColor=Fg;
        foreach(var title in new[]{UiLang.T("Validatore"),UiLang.T("Stato"),UiLang.T("Stake AUR"),"Fee %",UiLang.T("Mia delega"),UiLang.T("Ricompense")})stakingGrid.Columns.Add(new DataGridViewTextBoxColumn{HeaderText=title,MinimumWidth=70,FillWeight=title==UiLang.T("Validatore")?160:100,SortMode=DataGridViewColumnSortMode.NotSortable});
        valTab.Controls.Add(stakingGrid);StyleOutput(stakingPositions);posTab.Controls.Add(stakingPositions);layout.Controls.Add(inner,0,2);
        var ops=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=4,RowCount=1};for(int i=0;i<4;i++)ops.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,25));
        ops.Controls.Add(B(UiLang.T("Delega"),delegate{_=ExecuteStakingAsync("delegate");}),0,0);ops.Controls.Add(B(UiLang.T("Undelega"),delegate{_=ExecuteStakingAsync("unbond");}),1,0);ops.Controls.Add(B(UiLang.T("Redelega"),delegate{_=ExecuteStakingAsync("redelegate");}),2,0);ops.Controls.Add(B(UiLang.T("Ritira reward"),delegate{_=ExecuteStakingAsync("reward");}),3,0);layout.Controls.Add(ops,0,3);
        StyleInput(stakingHash);stakingHash.ReadOnly=true;stakingHash.Font=new Font("Consolas",10);stakingHash.MaxLength=64;layout.Controls.Add(stakingHash,0,4);
        var bottom=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=2,RowCount=1};bottom.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,50));bottom.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,50));
        bottom.Controls.Add(B(UiLang.T("Copia TXID staking"),delegate{if(ValidHistoryHash(stakingHash.Text))Clipboard.SetText(stakingHash.Text);}),0,0);
        bottom.Controls.Add(B(UiLang.T("Verifica on-chain"),delegate{if(ValidHistoryHash(stakingHash.Text)){hash.Text=stakingHash.Text;stakingTabs.SelectedTab=stakingVerifyPage;VerifyTx();}}),1,0);layout.Controls.Add(bottom,0,5);
        page.Controls.Add(layout);tabs.SelectedIndexChanged+=delegate{if(tabs.SelectedTab==page){stakingAttempt=DateTime.MinValue;_=RefreshStakingAsync(false);}};
    }
    private void ResetStakingAddress(){stakingEpoch++;stakingSnapshot=null;stakingAttempt=DateTime.MinValue;stakingGrid.Rows.Clear();stakingPositions.Clear();stakingHash.Clear();stakingSummary.Text=UiLang.T("Delegati: — | Ricompense: — | In sblocco: —");stakingStatus.Text=UiLang.T("Indirizzo cambiato: in attesa del nodo.");}
    private void RenderStaking(StakingSnapshot result){
        string selected=SelectedStakingValidator()==null?"":SelectedStakingValidator().Address;
        stakingGrid.Rows.Clear();int active=0;
        foreach(var v in result.Validators){if(v.Eligible)active++;int row=stakingGrid.Rows.Add(v.Name,StakeState(v),Fmt(v.Tokens),(v.Commission*100).ToString("0.##",CultureInfo.InvariantCulture),Fmt(v.Delegated),StakeRewardFmt(v.Reward));var r=stakingGrid.Rows[row];r.Tag=v;r.Cells[0].ToolTipText=v.Address;r.Cells[1].Style.ForeColor=v.Eligible?Color.LightGreen:Gold;foreach(DataGridViewCell cell in r.Cells)if(cell.ToolTipText=="")cell.ToolTipText=Convert.ToString(cell.Value,CultureInfo.InvariantCulture);if(v.Address==selected)stakingGrid.CurrentCell=r.Cells[0];}
        stakingSummary.Text=UiLang.T("Delegati: ")+Fmt(result.Delegated)+UiLang.T(" AUR | Ricompense: ")+StakeRewardFmt(result.Reward)+UiLang.T(" AUR\r\nIn sblocco: ")+Fmt(result.Unbonding)+UiLang.T(" AUR | Periodo: ")+result.UnbondTime;
        stakingPositions.Text=result.Positions;stakingStatus.Text=active+UiLang.T(" attivi / ")+result.MaxValidators+UiLang.T(" max | blocco ")+result.Height+" | "+DateTime.Now.ToString("HH:mm:ss");
    }
    private StakingValidator SelectedStakingValidator(){return stakingGrid.CurrentRow==null?null:stakingGrid.CurrentRow.Tag as StakingValidator;}
    private async Task RefreshStakingAsync(bool force){
        if(closing||IsDisposed||stakingPage==null)return;
        if(!nodeOnline){stakingStatus.Text=UiLang.T("Nodo non verificato: dati staking non aggiornati.");return;}
        if(!force&&stakingTabs.SelectedTab!=stakingPage)return;
        if(busy||nodeOperation||stakingReading||!force&&(DateTime.UtcNow-stakingAttempt).TotalSeconds<30)return;
        string a=address.Text.Trim();if(!HasReceiveChecksum(a)){stakingStatus.Text=UiLang.T("Indirizzo Bech32 non valido.");return;}
        stakingReading=true;stakingAttempt=DateTime.UtcNow;long epoch=stakingEpoch,ne=nodeEpoch;stakingStatus.Text=UiLang.T("Lettura staking in corso...");
        try{var result=await Task.Run(()=>ReadStaking(a));if(!closing&&!IsDisposed&&epoch==stakingEpoch&&ne==nodeEpoch&&nodeOnline&&address.Text.Trim()==a&&!busy){stakingSnapshot=result;RenderStaking(result);}}
        catch(Exception ex){if(!closing&&!IsDisposed&&epoch==stakingEpoch){stakingSnapshot=null;stakingStatus.Text=UiLang.T("Staking non verificato: ")+ex.Message;stakingPositions.Text=UiLang.T("Lettura incompleta. Dati precedenti non utilizzabili per firmare.\r\n")+ex.Message;stakingSummary.Text=UiLang.T("Delegati: — | Ricompense: — | In sblocco: —");stakingGrid.Rows.Clear();}}
        finally{stakingReading=false;}
    }
    private sealed class StakeRequest {public string Destination;public decimal Amount;}
    private StakeRequest AskStakeRequest(string operation,StakingValidator source,StakingSnapshot snapshot){
        using(var f=new Form{Text="AURUM | "+operation,StartPosition=FormStartPosition.CenterParent,FormBorderStyle=FormBorderStyle.FixedDialog,MaximizeBox=false,MinimizeBox=false,ClientSize=new Size(630,250),BackColor=Bg,ForeColor=Fg,Font=Font}){
            var p=new TableLayoutPanel{Dock=DockStyle.Fill,Padding=new Padding(12),ColumnCount=1,RowCount=5};foreach(int h in new[]{58,35,35,45})p.RowStyles.Add(new RowStyle(SizeType.Absolute,h));p.RowStyles.Add(new RowStyle(SizeType.Percent,100));
            p.Controls.Add(L(UiLang.T("Validatore selezionato: ")+source.Name+"\r\n"+source.Address,10,Fg),0,0);
            var input=new TextBox{MaxLength=24};StyleInput(input);p.Controls.Add(input,0,1);
            var target=new ComboBox{Dock=DockStyle.Fill,DropDownStyle=ComboBoxStyle.DropDownList};
            if(operation=="redelegate"){foreach(var v in snapshot.Validators)if(v.Eligible&&v.Address!=source.Address)target.Items.Add(v);if(target.Items.Count>0)target.SelectedIndex=0;p.Controls.Add(target,0,2);}else p.Controls.Add(L(UiLang.T("Importo AUR (max 8 decimali) • TESTNET"),10,Muted),0,2);
            var b=new Button{Text=UiLang.T("Rivedi operazione"),Dock=DockStyle.Fill,BackColor=Gold,ForeColor=Color.Black};p.Controls.Add(b,0,3);StakeRequest result=null;
            b.Click+=delegate{string s=input.Text.Trim().Replace(',','.');decimal n;if(!Regex.IsMatch(s,@"^[0-9]+(\.[0-9]{1,8})?$")||!Decimal.TryParse(s,NumberStyles.AllowDecimalPoint,CultureInfo.InvariantCulture,out n)||n<=0||n>1000000m){MessageBox.Show(f,UiLang.T("Importo non valido."));return;}var dest=target.SelectedItem as StakingValidator;if(operation=="redelegate"&&dest==null){MessageBox.Show(f,UiLang.T("Seleziona un validatore di destinazione."));return;}result=new StakeRequest{Amount=n*AurScale,Destination=dest==null?null:dest.Address};f.DialogResult=DialogResult.OK;};
            p.Controls.Add(L(UiLang.T("Nessuna firma in questa schermata. Verifica la conferma successiva."),9,Muted),0,4);f.Controls.Add(p);f.AcceptButton=b;return f.ShowDialog(this)==DialogResult.OK?result:null;
        }
    }
    private async Task ExecuteStakingAsync(string operation){
        if(closing||busy||nodeOperation||stakingReading)return;string pass=null;bool broadcast=false;
        try{
            var selected=SelectedStakingValidator();if(!nodeOnline||stakingSnapshot==null||selected==null)throw new Exception(UiLang.T("Aggiorna staking e seleziona un validatore verificato."));
            string a=Address(),n=Alias();if(!HasReceiveChecksum(a)||stakingSnapshot.Address!=a||!ValidValoper(selected.Address))throw new Exception(UiLang.T("Profilo staking non corrispondente."));
            SetBusy(true);var snapshot=await Task.Run(()=>{VerifySha(cli,BinarySha);return ReadStaking(a);});
            var source=snapshot.Validators.Find(v=>v.Address==selected.Address);if(source==null)throw new Exception(UiLang.T("Validatore non presente nel nuovo snapshot."));
            stakingSnapshot=snapshot;RenderStaking(snapshot);
            if(operation=="delegate"&&!source.Eligible)throw new Exception(UiLang.T("Delega limitata a validatori attivi non jailed."));
            if((operation=="unbond"||operation=="redelegate")&&source.Delegated<=0)throw new Exception(UiLang.T("Nessuna delega per questo validatore."));
            if(operation=="reward"&&Decimal.Truncate(source.Reward)<1)throw new Exception(UiLang.T("Nessuna ricompensa intera in uaur riscattabile per questo validatore."));
            StakeRequest request=operation=="reward"?new StakeRequest():AskStakeRequest(operation,source,snapshot);if(request==null)return;
            if((operation=="unbond"||operation=="redelegate")&&request.Amount>source.Delegated)throw new Exception(UiLang.T("Importo superiore alla delega corrente."));
            string command,label;
            string coin=request.Amount.ToString("0",CultureInfo.InvariantCulture)+"uaur";
            if(operation=="delegate"){command="tx staking delegate "+source.Address+" "+coin;label=UiLang.T("Delega");}
            else if(operation=="unbond"){command="tx staking unbond "+source.Address+" "+coin;label=UiLang.T("Undelega");}
            else if(operation=="redelegate"){if(!ValidValoper(request.Destination)||request.Destination==source.Address||!snapshot.Validators.Exists(v=>v.Address==request.Destination&&v.Eligible))throw new Exception(UiLang.T("Destinazione redelega non valida."));command="tx staking redelegate "+source.Address+" "+request.Destination+" "+coin;label=UiLang.T("Redelega");}
            else if(operation=="reward"){command="tx distribution withdraw-rewards "+source.Address;label=UiLang.T("Ritira ricompense");}
            else throw new Exception(UiLang.T("Operazione sconosciuta."));
            decimal available=await Task.Run(()=>{CheckNetwork();return QueryBalance(a);});if(available<Fee+(operation=="delegate"?request.Amount:0))throw new Exception(UiLang.T("Saldo liquido insufficiente per importo e commissione."));
            string text=label+UiLang.T(" • SOLO TESTNET\nWallet: ")+a+UiLang.T("\nValidatore: ")+source.Name+"\n"+source.Address+"\n"+(operation=="reward"?UiLang.T("Ricompensa stimata: ")+StakeRewardFmt(source.Reward)+UiLang.T(" AUR (puo variare)\n"): UiLang.T("Importo: ")+Fmt(request.Amount)+" AUR\n")+(operation=="redelegate"?UiLang.T("Destinazione: ")+request.Destination+"\n":"")+UiLang.T("Commissione fissa: ")+Fmt(Fee)+" AUR | Gas: "+StakingGas+UiLang.T("\nPeriodo sblocco: ")+snapshot.UnbondTime+UiLang.T(". Redelega/undelega soggette ai limiti della rete. Rischio slashing; ricompense non garantite.\n\nAutorizzi la firma locale?");
            if(MessageBox.Show(this,text,UiLang.T("Conferma staking AURUM"),MessageBoxButtons.OKCancel,MessageBoxIcon.Warning)!=DialogResult.OK)return;
            pass=Password(false);if(pass==null)return;
            var k=await Task.Run(()=>SecretCommand("keys show "+n+" --keyring-backend file --output json",pass+"\n","address"));if(S(k,"address")!=a)throw new Exception(UiLang.T("Alias e indirizzo non corrispondono: firma annullata."));
            string args=command+" --from "+a+" --chain-id "+Chain+" --node "+Rpc+" --keyring-backend file --gas "+StakingGas.ToString(CultureInfo.InvariantCulture)+" --fees "+Fee.ToString("0",CultureInfo.InvariantCulture)+"uaur --broadcast-mode sync --output json --yes";
            status.Text=UiLang.T("Firma staking locale e trasmissione...");
            // No automatic retries, no private output, no commission withdrawal from validator.
            var r=await Task.Run(()=>{CheckNetwork();VerifySha(cli,BinarySha);broadcast=true;return SecretCommand(args,pass+"\n","txhash");});
            string h=S(r,"txhash");int code;if(!ValidHistoryHash(h)||!Int32.TryParse(S(r,"code"),out code))throw new Exception(UiLang.T("Risposta staking non riconosciuta."));
            stakingHash.Text=hash.Text=h.ToUpperInvariant();receipt.Text="Txhash: "+h+"\r\nCode: "+code+"\r\n"+(code==0?UiLang.T("Accettata dal mempool; verifica on-chain necessaria."):UiLang.T("Rifiutata: verifica prima di ripetere."));
            status.Text=code==0?UiLang.T("Staking trasmesso: verifica on-chain necessaria."):UiLang.T("Staking rifiutato dal nodo.");stakingAttempt=DateTime.MinValue;lastAutoAttempt=DateTime.MinValue;historyAttempt=DateTime.MinValue;
        }catch(Exception ex){Error(broadcast?new Exception(UiLang.T("Esito staking da verificare. Non ripetere alla cieca. ")+ex.Message):ex);}
        finally{pass=null;SetBusy(false);}
    }
}
