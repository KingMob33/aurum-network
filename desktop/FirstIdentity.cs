
using System;
using System.Diagnostics;
using System.IO;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using System.Windows.Forms;

internal sealed partial class WalletForm {

    private static readonly string PublicAlphaData =
        Path.Combine(
            Environment.GetFolderPath(
                Environment.SpecialFolder.LocalApplicationData),
            "AurumDesktopTestnet2");

    private static readonly string PublicAlphaKeyringHome =
        Path.Combine(PublicAlphaData,"wallet-home");

    private static string GenerateFirstPeer(
        string engine,string key) {

        VerifySha(engine,ChatSha);

        if(File.Exists(key))
            throw new Exception("Peer key already exists.");

        var si=new ProcessStartInfo(
            engine,"-generate-peer-key -key "+ChatArg(key)) {
            UseShellExecute=false,
            CreateNoWindow=true,
            RedirectStandardOutput=true,
            RedirectStandardError=true,
            WorkingDirectory=Path.GetDirectoryName(engine)
        };

        using(var p=Process.Start(si)) {
            if(p==null)
                throw new Exception("Cannot start Chat key generator.");

            var stdout=p.StandardOutput.ReadToEndAsync();
            var stderr=p.StandardError.ReadToEndAsync();

            if(!p.WaitForExit(20000)) {
                try{p.Kill();}catch{}
                throw new Exception("Peer generation timeout.");
            }

            if(!Task.WaitAll(new Task[]{stdout,stderr},3000)
                ||p.ExitCode!=0||!File.Exists(key))
                throw new Exception("Peer generation failed.");

            var m=Regex.Match(stdout.Result,
                @"(?m)^PEER_ID:\s*(12D3KooW[1-9A-HJ-NP-Za-km-z]{44})\s*$");

            if(!m.Success)
                throw new Exception("Invalid generated peer ID.");

            byte[] b=File.ReadAllBytes(key);
            try {
                byte[] magic=Encoding.ASCII.GetBytes(
                    "AURUM-P2P-DPAPI-V1\n");

                if(b.Length<=magic.Length)
                    throw new Exception("Invalid DPAPI key.");

                for(int i=0;i<magic.Length;i++)
                    if(b[i]!=magic[i])
                        throw new Exception("Invalid DPAPI header.");
            }
            finally { Array.Clear(b,0,b.Length); }

            return m.Groups[1].Value;
        }
    }

    private async Task PrepareFirstIdentityAsync() {

        if(busy||nodeOperation||closing||ChatStarting)return;

        SetBusy(true);

        try {

            string wallet=Address(),name=Alias();

            if(!HasReceiveChecksum(wallet))
                throw new Exception("Invalid wallet address.");

            string cfg=Path.Combine(
                PublicAlphaData,"chat-launch-v051.txt");

            if(File.Exists(cfg))
                throw new Exception(
                    "Chat identity already configured. No overwrite.");

            if(PortUsed(18788))
                throw new Exception(
                    "Existing Chat listener. Activation blocked.");

            if(!File.Exists(Path.Combine(
                PublicAlphaKeyringHome,
                "keyring-file","keyhash")))
                throw new Exception(
                    "Create or recover a wallet in Public Alpha first.");

            if(MessageBox.Show(this,
                "Create a new encrypted Chat identity for:\r\n\r\n"+
                wallet+
                "\r\n\r\nAuthorize the certificate in the signer console."+
                "\r\nNo transaction. No automatic publication.",
                "AURUM | TESTNET Chat",
                MessageBoxButtons.OKCancel,
                MessageBoxIcon.Question)!=DialogResult.OK)return;

            string baseDir=AppDomain.CurrentDomain.BaseDirectory;
            string engine=Path.Combine(baseDir,"AurumChat-v080.exe");
            string signer=Path.Combine(baseDir,"AurumIdentity-v02.exe");
            string ca=Path.Combine(baseDir,"directory-ca.crt");

            VerifySha(engine,ChatSha);
            VerifySha(signer,RenewalSignerSha);
            VerifySha(ca,DirectoryCaSha);

            string dir=Path.Combine(
                PublicAlphaData,"chat-identities",
                Guid.NewGuid().ToString("N"));

            Directory.CreateDirectory(dir);
            Directory.CreateDirectory(Path.Combine(dir,"contacts-v07"));

            File.Copy(ca,Path.Combine(dir,"directory-ca.crt"),false);

            string key=Path.Combine(dir,"peer-v076.dpapi");
            string cert=Path.Combine(dir,"identity.json");

            status.Text="Generating protected Chat identity...";

            string peer=await Task.Run(
                ()=>GenerateFirstPeer(engine,key));

            if(closing)return;

            var requested=new RenewalCertificate {
                Wallet=wallet,
                Peer=peer
            };

            status.Text="Authorize identity in signer console...";

            await Task.Run(()=>SignRenewalCandidate(
                signer,PublicAlphaKeyringHome,name,requested,cert));

            string digest=RenewalHash(cert);

            await Task.Run(
                ()=>VerifyRenewalCertificate(signer,cert,false));

            var next=ReadRenewalCertificate(cert);

            if(closing)return;

            if(RenewalHash(cert)!=digest||
               next.Wallet!=wallet||
               next.Peer!=peer||
               next.Expires<=DateTimeOffset.UtcNow.ToUnixTimeSeconds()||
               Address()!=wallet||Alias()!=name)
                throw new Exception("Identity validation failed.");

            if(File.Exists(cfg)||PortUsed(18788))
                throw new Exception("Chat configuration changed.");

            string temp=cfg+"."+Guid.NewGuid().ToString("N")+".tmp";

            File.WriteAllLines(temp,
                new[]{dir,"identity.json"},
                new UTF8Encoding(false));

            File.Move(temp,cfg);

            status.Text="CHAT IDENTITY VERIFIED - PUBLISH MY WALLET IN CHAT";

            MessageBox.Show(this,
                "Chat identity created and verified.\r\n"+
                "The private peer key is protected by Windows DPAPI.\r\n"+
                "The certificate has not been published.\r\n"+
                "Network configuration is required to connect.",
                "AURUM",
                MessageBoxButtons.OK,
                MessageBoxIcon.Information);

        }
        catch(Exception ex) {
            if(!closing)Error(ex);
        }
        finally {
            if(!closing)SetBusy(false);
        }
    }
}
