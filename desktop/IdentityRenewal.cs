using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.Security.Cryptography;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using System.Windows.Forms;

internal sealed partial class WalletForm {
    private const string RenewalSignerSha = "48B398AE935F67F8FCC64A3BFCB0CD5ECEDDBF809029832A0878B841C2B208DD";
    private static string RenewalText(string it,string en,string es) { return UiLang.Pick(it,en,es); }
    private sealed class RenewalCertificate {
        public string Wallet, Peer, Network, Genesis;
        public long Issued, Expires;
    }
    private static string RenewalHash(string path) {
        using(var sha=SHA256.Create()) using(var f=File.OpenRead(path))
            return BitConverter.ToString(sha.ComputeHash(f)).Replace("-","");
    }
    private RenewalCertificate ReadRenewalCertificate(string path) {
        var info=new FileInfo(path);
        if(!info.Exists || info.Length<1 || info.Length>8192)throw new Exception("Invalid certificate file size.");
        var id=D(Parse(File.ReadAllText(path)),"identity");
        long issued,expires;
        var cert=new RenewalCertificate { Wallet=S(id,"wallet"),Peer=S(id,"peer_id"),Network=S(id,"network"),Genesis=S(id,"genesis") };
        if(S(id,"version")!="1" || !HasReceiveChecksum(cert.Wallet) || !Regex.IsMatch(cert.Peer,@"\A12D3KooW[1-9A-HJ-NP-Za-km-z]{44}\z") || cert.Network!=Chain || cert.Genesis!=GenesisSha ||
           !Int64.TryParse(S(id,"issued_at"),NumberStyles.None,CultureInfo.InvariantCulture,out issued) ||
           !Int64.TryParse(S(id,"expires_at"),NumberStyles.None,CultureInfo.InvariantCulture,out expires) ||
           issued<=0 || issued>DateTimeOffset.UtcNow.ToUnixTimeSeconds()+60 || expires<=issued || expires-issued>2592000)
            throw new Exception("Invalid certificate fields or network.");
        cert.Issued=issued;cert.Expires=expires;return cert;
    }
    private static void VerifyRenewalCertificate(string signer,string path,bool historical) {
        VerifySha(signer,RenewalSignerSha);
        var si=new ProcessStartInfo(signer,(historical?"-verify-historical ":"-verify ")+ChatArg(path)) {
            UseShellExecute=false,CreateNoWindow=true,RedirectStandardOutput=true,RedirectStandardError=true,
            WorkingDirectory=Path.GetDirectoryName(signer)
        };
        using(var p=Process.Start(si)) {
            if(p==null)throw new Exception("Cannot start identity verifier.");
            var stdout=p.StandardOutput.ReadToEndAsync();var stderr=p.StandardError.ReadToEndAsync();
            if(!p.WaitForExit(20000)) {try{p.Kill();p.WaitForExit(3000);}catch{} throw new Exception("Identity verifier timeout.");}
            if(!Task.WaitAll(new Task[]{stdout,stderr},3000) || p.ExitCode!=0 ||
               !Array.Exists(stdout.Result.Split(new[]{'\r','\n'},StringSplitOptions.RemoveEmptyEntries),s=>s==(historical?"HISTORICAL SIGNATURE: VALID":"SIGNATURE: VALID")))
                throw new Exception("Identity signature verification failed.");
        }
    }
    private static void SignRenewalCandidate(string signer,string home,string name,RenewalCertificate old,string candidate) {
        VerifySha(signer,RenewalSignerSha);
        if(File.Exists(candidate))throw new Exception("Candidate already exists.");
        // Native console: the signer owns password entry and the AUTHORIZE prompt.
        // No password is passed via arguments, redirected stdin, logs or WebView.
        string args="-home "+ChatArg(home)+" -name "+ChatArg(name)+" -wallet "+ChatArg(old.Wallet)+" -peer "+ChatArg(old.Peer)+" -out "+ChatArg(candidate);
        using(var p=Process.Start(new ProcessStartInfo(signer,args){UseShellExecute=true,WindowStyle=ProcessWindowStyle.Normal,WorkingDirectory=Path.GetDirectoryName(signer)})) {
            if(p==null)throw new Exception("Cannot start identity signer.");
            if(!p.WaitForExit(300000)) {try{p.Kill();p.WaitForExit(3000);}catch{} throw new Exception("Signer timeout. No identity activated.");}
            if(p.ExitCode!=0)throw new Exception("Signing cancelled or failed. No identity activated.");
        }
    }
    private async Task PrepareIdentityRenewalAsync() {
        if(busy||nodeOperation||closing||ChatStarting)return;
        SetBusy(true);
        try {
            string wallet=Address(),name=Alias();
            if(!HasReceiveChecksum(wallet))throw new Exception("Invalid selected wallet checksum.");
            string signer=Path.Combine(AppDomain.CurrentDomain.BaseDirectory,"AurumIdentity-v02.exe");
            string original=ConfiguredIdentityPath();
            string oldHash=RenewalHash(original);
            await Task.Run(()=>VerifyRenewalCertificate(signer,original,true));
            var old=ReadRenewalCertificate(original);
            if(RenewalHash(original)!=oldHash || old.Wallet!=wallet)throw new Exception("Certificate changed or does not match the selected wallet.");
            string home=PublicAlphaKeyringHome;
            if(!Directory.Exists(Path.Combine(home,"keyring-file")) || !File.Exists(Path.Combine(home,"keyring-file","keyhash")))throw new Exception("Existing encrypted keyring not found. Select its parent HOME folder. No keyring created.");
            string summary=RenewalText("Generare un nuovo certificato di 30 giorni? Nella console del Signer inserisci la password del keyring e digita AUTHORIZE. Nessun pagamento; il certificato originale resta attivo e invariato.","Generate a new 30-day certificate? In the signer console, enter your keyring password and type AUTHORIZE. No payment; the original certificate remains unchanged.","¿Generar un certificado de 30 dias? En la consola del firmante, introduce la clave del keyring y escribe AUTHORIZE. Sin pago; el certificado original no cambia.");
            summary+="\r\n\r\nWallet: "+wallet+"\r\nAlias: "+name+"\r\nPeer: "+old.Peer+"\r\nExpires: "+DateTimeOffset.FromUnixTimeSeconds(old.Expires).LocalDateTime.ToString("g")+"\r\n\r\nKeyring HOME: "+home;
            if(MessageBox.Show(this,summary,"AURUM | Identity renewal TESTNET",MessageBoxButtons.OKCancel,MessageBoxIcon.Question)!=DialogResult.OK)return;
            string candidate=Path.Combine(Path.GetDirectoryName(original),"identity-renewal-candidate-"+Guid.NewGuid().ToString("N")+".json");
            if(RenewalHash(original)!=oldHash)throw new Exception("Original certificate changed before signing.");
            status.Text=RenewalText("Autorizza il rinnovo nella console del Signer...","Authorize renewal in the signer console...","Autoriza la renovacion en la consola del firmante...");
            await Task.Run(()=>SignRenewalCandidate(signer,home,name,old,candidate));
            string candidateHash=RenewalHash(candidate);
            await Task.Run(()=>VerifyRenewalCertificate(signer,candidate,false));
            var next=ReadRenewalCertificate(candidate);
            if(RenewalHash(candidate)!=candidateHash || RenewalHash(original)!=oldHash || next.Wallet!=old.Wallet || next.Peer!=old.Peer || next.Network!=old.Network || next.Genesis!=old.Genesis || next.Issued<=old.Issued || next.Expires<=old.Expires || next.Expires<=DateTimeOffset.UtcNow.ToUnixTimeSeconds())
                throw new Exception("Renewal validation failed. Do not activate the candidate.");
            status.Text="IDENTITY RENEWAL CANDIDATE: VERIFIED (NOT ACTIVATED)";
            if(IsActiveRenewalCertificate(original)) {
                string prompt=RenewalText("Attivare e pubblicare il certificato verificato? La Chat Desktop verra riavviata. Il vecchio certificato sara conservato come backup. Non inviare messaggi durante questa operazione. Nessun rollback automatico dopo l'attivazione.","Activate and publish the verified certificate? Desktop Chat will restart. The old certificate will be backed up. Do not send messages during this operation. No automatic rollback after activation.","¿Activar y publicar el certificado verificado? Se reiniciara Chat Desktop. Se guardara una copia del certificado anterior. No envies mensajes durante la operacion. No se revertira automaticamente.");
                if(MessageBox.Show(this,prompt+"\r\n\r\nWallet: "+wallet+"\r\nExpires: "+DateTimeOffset.FromUnixTimeSeconds(next.Expires).LocalDateTime.ToString("g"),"AURUM | Identity activation TESTNET",MessageBoxButtons.OKCancel,MessageBoxIcon.Question)==DialogResult.OK) {
                    if(ChatStarting)throw new Exception("Chat startup in progress. Candidate retained: "+candidate);
                    LockChatWallet(wallet);
                    renewalActivation=true;
                    if(chatView!=null)chatView.Visible=false;
                    try {
                        status.Text="Activating verified Identity...";
                        string backup=await Task.Run(()=>ActivateRenewal(signer,original,oldHash,old,candidate,candidateHash,next));
                        status.Text="IDENTITY ACTIVATED AND DIRECTORY VERIFIED";
                        MessageBox.Show(this,"IDENTITY ACTIVATED AND DIRECTORY VERIFIED\r\nDesktop Chat restarted. Contacts may take a few minutes to refresh.\r\nBackup: "+backup,"AURUM | Identity renewal",MessageBoxButtons.OK,MessageBoxIcon.Information);
                        return;
                    } finally {renewalActivation=false;}
                }
            }
            MessageBox.Show(this,"IDENTITY RENEWAL CANDIDATE: VERIFIED\r\n\r\n"+candidate+"\r\n\r\nExpires: "+DateTimeOffset.FromUnixTimeSeconds(next.Expires).LocalDateTime.ToString("g")+"\r\nSHA256: "+candidateHash+"\r\n\r\nOriginal unchanged. Candidate not published or activated.","AURUM | Identity renewal",MessageBoxButtons.OK,MessageBoxIcon.Information);
        } catch(Exception ex) { if(!closing)Error(ex); }
        finally { if(!closing)SetBusy(false); }
    }
}
