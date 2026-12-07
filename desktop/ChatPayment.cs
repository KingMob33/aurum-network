using System;
using System.Drawing;
using System.Threading.Tasks;
using System.Windows.Forms;

internal sealed partial class WalletForm {
    private bool chatPaymentReading;
    private Label chatPaymentStatus;
    private TextBox chatPaymentHash;
    // Fixed read-only script. No web messages, host objects, keyring or signer exposed to WebView2.
    // The selected address comes from the existing authenticated /state view, not message text.
    private const string ReadChatSelection = @"(()=>{
        if(typeof healthy==='undefined'||!healthy||typeof state==='undefined'||state.expired!==false||typeof selected!=='string')return null;
        const c=(state.contacts||[]).find(x=>x.wallet===selected);
        if(!c||c.connected!==true||c.expired!==false)return null;
        return {sender:state.wallet,recipient:c.wallet};
    })()";
    private bool IsChatPaymentPage() {
        return chatView!=null && chatView.Visible && chatView.CoreWebView2!=null &&
            String.Equals(chatView.CoreWebView2.Source,ChatUrl,StringComparison.Ordinal);
    }
    private void BuildChatPayment(TableLayoutPanel panel) {
        var controls=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=3,RowCount=1,Margin=new Padding(0)};
        controls.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,46));controls.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,25));controls.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,29));
        controls.Controls.Add(B(UiLang.T("Invia AUR al contatto"),delegate{_=PayChatContactAsync();}),0,0);
        controls.Controls.Add(B(UiLang.T("Copia TXID"),delegate{if(ValidHistoryHash(chatPaymentHash.Text))Clipboard.SetText(chatPaymentHash.Text);}),1,0);
        controls.Controls.Add(B(UiLang.T("Verifica on-chain"),delegate{if(!busy&&!nodeOperation&&ValidHistoryHash(chatPaymentHash.Text)){hash.Text=chatPaymentHash.Text;historyTabs.SelectedTab=historyVerifyPage;VerifyTx();}}),2,0);
        panel.Controls.Add(controls,0,2);
        chatPaymentStatus=L(UiLang.T("Pagamenti TESTNET: scegli un contatto verificato online. Ricevuta locale."),9,Muted);panel.Controls.Add(chatPaymentStatus,0,3);
        chatPaymentHash=new TextBox{ReadOnly=true,MaxLength=64,AccessibleName=UiLang.T("Ultimo TXID pagamento Chat")};StyleInput(chatPaymentHash);panel.Controls.Add(chatPaymentHash,0,4);
    }
    private async Task PayChatContactAsync() {
        if(chatPaymentReading||busy||nodeOperation||closing)return;
        chatPaymentReading=true;
        try {
            if(!IsChatPaymentPage())throw new Exception(UiLang.T("Apri prima la Chat locale."));
            int pid=await Task.Run(()=>{int id=ChatListenerPid();CheckChatListener();return id;});
            if(closing||busy||nodeOperation||!IsChatPaymentPage())return;
            string raw=await chatView.CoreWebView2.ExecuteScriptAsync(ReadChatSelection);
            await Task.Run(()=>{CheckChatListener();if(ChatListenerPid()!=pid)throw new Exception(UiLang.T("Il servizio Chat e cambiato. Riprova."));});
            if(closing||busy||nodeOperation||!IsChatPaymentPage())return;
            if(String.IsNullOrWhiteSpace(raw)||raw=="null")throw new Exception(UiLang.T("Seleziona un contatto verificato online con certificato valido."));
            var proposal=Parse(raw);string sender=S(proposal,"sender"),recipient=S(proposal,"recipient");
            if(!HasReceiveChecksum(sender)||!HasReceiveChecksum(recipient)||sender==recipient)throw new Exception(UiLang.T("Indirizzo Chat non valido."));
            if(Address()!=sender)throw new Exception(UiLang.T("Il wallet selezionato non coincide con l'identita Chat. Pagamento annullato."));
            string input=ChatPaymentAmount(recipient);
            if(input==null||closing||busy||nodeOperation)return;
            chatPaymentHash.Clear();chatPaymentStatus.Text=UiLang.T("Nessun TXID restituito. Verifica lo storico prima di ripetere.");
            // The destination and amount are captured, not read from mutable WebView or wallet controls again.
            await SendCoreAsync(recipient,input,sender,(h,code)=>{
                chatPaymentHash.Text=h;
                chatPaymentStatus.Text=code==0?UiLang.T("Accettata dal mempool. Verifica on-chain necessaria."):UiLang.T("Rifiutata dal nodo. Verifica prima di ripetere.");
            });
        }catch(Exception ex){if(!closing)Error(ex);}
        finally{chatPaymentReading=false;}
    }
    private string ChatPaymentAmount(string recipient) {
        using(var dialog=new Form{Text=UiLang.T("AURUM | Pagamento Chat TESTNET"),StartPosition=FormStartPosition.CenterParent,FormBorderStyle=FormBorderStyle.FixedDialog,MaximizeBox=false,MinimizeBox=false,ClientSize=new Size(550,235),BackColor=Bg,ForeColor=Fg,Font=Font,ShowInTaskbar=false}) {
            var layout=new TableLayoutPanel{Dock=DockStyle.Fill,Padding=new Padding(12),ColumnCount=1,RowCount=5};
            foreach(int h in new[]{35,36,36,44,44})layout.RowStyles.Add(new RowStyle(SizeType.Absolute,h));
            layout.Controls.Add(L(UiLang.T("Destinatario dal certificato Chat: verifica l'indirizzo pubblico."),10,Muted),0,0);
            var target=new TextBox{Text=recipient,ReadOnly=true};StyleInput(target);layout.Controls.Add(target,0,1);
            layout.Controls.Add(L(UiLang.T("Importo AUR (max 8 decimali) · Fee prevista 0,0001 AUR"),10,Fg),0,2);
            var input=new TextBox{MaxLength=24};StyleInput(input);layout.Controls.Add(input,0,3);
            var buttons=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=2,RowCount=1};buttons.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,50));buttons.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,50));
            var cancel=new Button{Text=UiLang.T("Annulla"),Dock=DockStyle.Fill,DialogResult=DialogResult.Cancel,BackColor=PanelBg,ForeColor=Fg};
            var next=new Button{Text=UiLang.T("Rivedi pagamento"),Dock=DockStyle.Fill,DialogResult=DialogResult.OK,BackColor=Gold,ForeColor=Color.Black};
            buttons.Controls.Add(cancel,0,0);buttons.Controls.Add(next,1,0);layout.Controls.Add(buttons,0,4);dialog.Controls.Add(layout);dialog.CancelButton=cancel;dialog.AcceptButton=next;dialog.ActiveControl=input;
            return dialog.ShowDialog(this)==DialogResult.OK?input.Text:null;
        }
    }
}
