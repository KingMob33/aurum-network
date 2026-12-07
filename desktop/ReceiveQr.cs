using System;
using System.Drawing;
using System.IO;
using System.Windows.Forms;
using QRCoder;

internal sealed partial class WalletForm {
    // Validate Bech32 checksum in addition to the existing format check; QR encodes only public address.
    private static uint Bech32Step(uint chk,int value) {
        uint top=chk>>25;chk=((chk&0x1ffffffu)<<5)^(uint)value;
        uint[] gen={0x3b6a57b2u,0x26508e6du,0x1ea119fau,0x3d4233ddu,0x2a1462b3u};
        for(int i=0;i<5;i++)if(((top>>i)&1u)!=0)chk^=gen[i];return chk;
    }
    private static bool HasReceiveChecksum(string a) {
        if(!IsAddressFormat(a))return false;
        uint chk=1;foreach(char c in "aur")chk=Bech32Step(chk,c>>5);chk=Bech32Step(chk,0);
        foreach(char c in "aur")chk=Bech32Step(chk,c&31);
        const string alphabet="qpzry9x8gf2tvdw0s3jn54khce6mua7l";
        foreach(char c in a.Substring(4)){int v=alphabet.IndexOf(c);if(v<0)return false;chk=Bech32Step(chk,v);}return chk==1;
    }
    private void ShowReceiveQr() {
        string a=Address();if(!HasReceiveChecksum(a))throw new Exception(UiLang.T("Checksum Bech32 non valido: controlla l'indirizzo prima di ricevere."));
        using(var gen=new QRCodeGenerator())
        using(var data=gen.CreateQrCode(a,QRCodeGenerator.ECCLevel.M))
        using(var qr=new PngByteQRCode(data))
        using(var stream=new MemoryStream(qr.GetGraphic(7)))
        using(var decoded=Image.FromStream(stream))
        using(var bitmap=new Bitmap(decoded))
        using(var dialog=new Form{Text=UiLang.T("AURUM — Ricevi (TESTNET 2)"),StartPosition=FormStartPosition.CenterParent,ClientSize=new Size(500,465),MinimumSize=new Size(460,450),BackColor=PanelBg,ForeColor=Fg,ShowInTaskbar=false}) {
            var layout=new TableLayoutPanel{Dock=DockStyle.Fill,Padding=new Padding(12),ColumnCount=1,RowCount=4};
            layout.RowStyles.Add(new RowStyle(SizeType.Absolute,46));layout.RowStyles.Add(new RowStyle(SizeType.Percent,100));layout.RowStyles.Add(new RowStyle(SizeType.Absolute,36));layout.RowStyles.Add(new RowStyle(SizeType.Absolute,44));
            layout.Controls.Add(L(UiLang.T("Indirizzo pubblico del profilo corrente. Verifica che sia il tuo wallet. Solo TESTNET 2."),10,Gold),0,0);
            var pic=new PictureBox{Dock=DockStyle.Fill,BackColor=Color.White,SizeMode=PictureBoxSizeMode.CenterImage,Image=bitmap};layout.Controls.Add(pic,0,1);
            var text=new TextBox{ReadOnly=true,Text=a};StyleInput(text);text.Font=new Font("Consolas",10);layout.Controls.Add(text,0,2);
            var copy=B(UiLang.T("Copia indirizzo pubblico"),delegate{Clipboard.SetText(a);status.Text=UiLang.T("Indirizzo pubblico copiato.");});actions.Remove(copy);layout.Controls.Add(copy,0,3);
            dialog.Controls.Add(layout);dialog.ShowDialog(this);pic.Image=null;
        }
    }
}
