using System;
using System.Diagnostics;
using System.IO;
using System.Threading.Tasks;

internal sealed partial class WalletForm {
    private static bool IsActiveRenewalCertificate(string path) {
        string cfg=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),"AurumDesktopTestnet1","chat-launch-v051.txt");
        if(!File.Exists(cfg))return false;
        var lines=File.ReadAllLines(cfg);
        return lines.Length==2 && Path.IsPathRooted(lines[0]) && Path.GetFileName(lines[1])==lines[1] &&
            String.Equals(Path.GetFullPath(Path.Combine(lines[0],lines[1])),Path.GetFullPath(path),StringComparison.OrdinalIgnoreCase);
    }
    private bool SameSignedIdentity(string a,string b) {
        var x=Parse(File.ReadAllText(a));var y=Parse(File.ReadAllText(b));
        var xi=D(x,"identity");var yi=D(y,"identity");
        foreach(string f in new[]{"version","network","genesis","wallet","peer_id","issued_at","expires_at","nonce"})
            if(S(xi,f)!=S(yi,f))return false;
        return S(x,"public_key")==S(y,"public_key") && S(x,"signature")==S(y,"signature");
    }
    // Only a process actually started by THIS Desktop instance may be stopped.
    // Never stop clients A/B or an independently launched listener.
    private static void StopOwnedRenewalChat() {
        int pid=ChatListenerPid(false);
        if(pid<=0) {
            if(PortUsed(18778))throw new Exception("Unexpected Chat listener.");
            if(ownedChatPid>0) {
                Process existing=null;
                try {existing=Process.GetProcessById(ownedChatPid);}catch(ArgumentException){}
                if(existing!=null)using(existing) {
                    if(!existing.HasExited && existing.StartTime.ToUniversalTime()==ownedChatStartUtc)
                        throw new Exception("Owned Chat still running without a listener. Stop it before retrying.");
                }
            }
            return;
        }
        if(pid!=ownedChatPid)throw new Exception("Chat was started externally. Stop only the Desktop Chat and reopen v0.6.7 before activating.");
        using(var proc=Process.GetProcessById(pid)) {
            if(proc.StartTime.ToUniversalTime()!=ownedChatStartUtc || !String.Equals(proc.MainModule.FileName,Path.Combine(AppDomain.CurrentDomain.BaseDirectory,"AurumChat-v080.exe"),StringComparison.OrdinalIgnoreCase))throw new Exception("Unexpected Chat process.");
            CheckChatListener();
            if(ChatListenerPid()!=pid)throw new Exception("Chat listener changed.");
            // The Go engine does not expose a shutdown API. Stop only this known process.
            proc.Kill();
            if(!proc.WaitForExit(10000))throw new Exception("Desktop Chat did not stop.");
        }
        if(PortUsed(18778))throw new Exception("Chat port still occupied.");
        ownedChatPid=0;
    }
    private static void RenewalDirectoryRequest(string ca,string wallet,string upload,string output) {
        VerifySha(ca,DirectoryCaSha);
        string curl=Path.Combine(Environment.SystemDirectory,"curl.exe");
        if(!File.Exists(curl))throw new Exception("Windows curl.exe not found.");
        if(File.Exists(output))throw new Exception("Directory response file already exists.");
        string args="--disable --silent --show-error --fail --proto =https --noproxy * --connect-timeout 8 --max-time 20 --max-filesize 8192 --cacert "+ChatArg(ca)+" --output "+ChatArg(output)+" --write-out %{http_code}";
        if(upload!=null)args+=" --request PUT --header "+ChatArg("Content-Type: application/json")+" --data-binary "+ChatArg("@"+upload);
        args+=" "+ChatArg(ConfiguredDirectoryOrigin()+"/v1/identities/"+wallet);
        using(var proc=Process.Start(new ProcessStartInfo(curl,args){UseShellExecute=false,CreateNoWindow=true,RedirectStandardOutput=true,RedirectStandardError=true})) {
            if(proc==null)throw new Exception("Cannot start directory request.");
            var stdout=proc.StandardOutput.ReadToEndAsync();var stderr=proc.StandardError.ReadToEndAsync();
            if(!proc.WaitForExit(25000)) {try{proc.Kill();proc.WaitForExit(3000);}catch{}throw new Exception("Directory request timed out; publication outcome may be unknown.");}
            if(!Task.WaitAll(new Task[]{stdout,stderr},3000)||proc.ExitCode!=0 || (upload==null?stdout.Result.Trim()!="200":stdout.Result.Trim()!="200" && stdout.Result.Trim()!="201" && stdout.Result.Trim()!="204"))
                throw new Exception("Directory request failed or unconfirmed. No automatic rollback.");
        }
    }
    private string ActivateRenewal(string signer,string original,string oldHash,RenewalCertificate old,string candidate,string candidateHash,RenewalCertificate next) {
        string dir=Path.GetDirectoryName(original),ca=Path.Combine(dir,"directory-ca.crt");
        string tag=Guid.NewGuid().ToString("N");
        string backup=Path.Combine(dir,"identity-backup-"+tag+".json"),stage=Path.Combine(dir,"identity-activation-"+tag+".tmp");
        string remote=Path.Combine(dir,"identity-directory-before-"+tag+".tmp"),reply=Path.Combine(dir,"identity-directory-put-"+tag+".tmp"),after=Path.Combine(dir,"identity-directory-after-"+tag+".tmp");
        bool committed=false,stopped=false;
        try {
            if(!IsActiveRenewalCertificate(original)||RenewalHash(original)!=oldHash||RenewalHash(candidate)!=candidateHash)throw new Exception("Identity or profile changed; activation aborted.");
            VerifySha(Path.Combine(AppDomain.CurrentDomain.BaseDirectory,"AurumChat-v080.exe"),ChatSha);
            VerifySha(signer,RenewalSignerSha);
            VerifySha(ca,DirectoryCaSha);
            if(!File.Exists(Path.Combine(dir,"peer-v076.dpapi"))||!Directory.Exists(Path.Combine(dir,"contacts-v07")))throw new Exception("Existing DPAPI key or contacts missing.");
            // Preflight remote: no overwrite if server already holds another certificate.
            RenewalDirectoryRequest(ca,old.Wallet,null,remote);
            ReadRenewalCertificate(remote);VerifyRenewalCertificate(signer,remote,true);
            if(!SameSignedIdentity(original,remote))throw new Exception("Directory differs from local identity; activation aborted. Candidate retained.");
            VerifyRenewalCertificate(signer,candidate,false);
            if(!IsActiveRenewalCertificate(original)||RenewalHash(original)!=oldHash||RenewalHash(candidate)!=candidateHash||next.Issued<=old.Issued||next.Expires<=old.Expires)throw new Exception("Identity changed during preflight.");
            File.Copy(candidate,stage,false);
            if(RenewalHash(stage)!=candidateHash)throw new Exception("Staged certificate mismatch.");
            StopOwnedRenewalChat();stopped=true;
            if(!IsActiveRenewalCertificate(original)||RenewalHash(original)!=oldHash||RenewalHash(candidate)!=candidateHash)throw new Exception("Identity changed before activation.");
            // Same-volume atomic file replacement; original filename/profile remain unchanged.
            File.Replace(stage,original,backup);
            committed=true;
            if(RenewalHash(original)!=candidateHash||RenewalHash(backup)!=oldHash)throw new Exception("Local activation verification failed.");
            // Start locally first: engine validates the certificate against the DPAPI device key.
            EnsureChatEngine(old.Wallet);stopped=false;
            if(RenewalHash(original)!=candidateHash)throw new Exception("Active identity changed before publication.");
            RenewalDirectoryRequest(ca,next.Wallet,original,reply);
            RenewalDirectoryRequest(ca,next.Wallet,null,after);
            ReadRenewalCertificate(after);VerifyRenewalCertificate(signer,after,false);
            if(!SameSignedIdentity(original,after)||RenewalHash(original)!=candidateHash)throw new Exception("Directory did not confirm the active certificate.");
            return backup;
        } catch(Exception ex) {
            // Do not roll back even when a PUT response is lost. Retain the signed candidate and backup.
            if(stopped&&!committed) {try {if(IsActiveRenewalCertificate(original)&&RenewalHash(original)==oldHash)EnsureChatEngine(old.Wallet);}catch{}}
            if(committed)throw new Exception("NEW CERTIFICATE KEPT LOCALLY. "+ex.Message+"\r\nBackup: "+backup+"\r\nCandidate: "+candidate+"\r\nOpen / retry local Chat, then use PUBLISH MY WALLET if needed. Verify Directory before any further renewal.",ex);
            throw new Exception(ex.Message+"\r\nCandidate retained: "+candidate,ex);
        } finally {
            foreach(string f in new[]{stage,remote,reply,after})try{if(File.Exists(f))File.Delete(f);}catch{}
        }
    }
}
