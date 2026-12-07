
using System;
using System.Collections.Generic;
using System.IO;
using System.Web.Script.Serialization;
using System.Windows.Forms;

internal sealed partial class WalletForm {

    private static string ConfiguredIdentityPath() {
        string cfg=Path.Combine(
            PublicAlphaData,"chat-launch-v051.txt");

        if(!File.Exists(cfg))
            throw new Exception("Activate Chat identity first.");

        var lines=File.ReadAllLines(cfg);

        if(lines.Length!=2 ||
           !Path.IsPathRooted(lines[0]) ||
           lines[1]!="identity.json")
            throw new Exception("Invalid Chat configuration.");

        string dir=Path.GetFullPath(lines[0]);
        string expected=Path.Combine(
            PublicAlphaData,"chat-identities");

        if(!String.Equals(
            Path.GetDirectoryName(dir),expected,
            StringComparison.OrdinalIgnoreCase))
            throw new Exception("Identity outside Public Alpha.");

        return Path.Combine(dir,"identity.json");
    }

    private static string VerifyChatWallet(
        string signer,string identity,string wallet) {

        var info=new FileInfo(identity);

        if(!info.Exists||info.Length<1||info.Length>8192)
            throw new Exception("Invalid Chat certificate.");

        string digest=RenewalHash(identity);

        VerifyRenewalCertificate(signer,identity,false);

        var json=new JavaScriptSerializer {
            MaxJsonLength=8192
        };

        var cert=json.DeserializeObject(
            File.ReadAllText(identity))
            as Dictionary<string,object>;

        if(cert==null||
           S(D(cert,"identity"),"wallet")!=wallet||
           RenewalHash(identity)!=digest)
            throw new Exception("Chat certificate wallet mismatch.");

        return digest;
    }

    private void LockChatWallet(string wallet) {

        if(Address()!=wallet)
            throw new Exception("Selected wallet changed.");

        Alias();

        if(chatWalletLock!="" && chatWalletLock!=wallet)
            throw new Exception("Another Chat wallet is locked.");

        chatWalletLock=wallet;
        alias.ReadOnly=true;
        address.ReadOnly=true;
    }

    private bool BlockChatWalletChange() {

        if(chatWalletLock=="")return false;

        MessageBox.Show(this,
            "Chat wallet locked for this session.\r\n"+
            "Close and reopen AURUM to select another wallet.",
            "AURUM - Chat security",
            MessageBoxButtons.OK,
            MessageBoxIcon.Information);

        return true;
    }
}
