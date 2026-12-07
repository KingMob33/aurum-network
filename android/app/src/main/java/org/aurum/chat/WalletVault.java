package org.aurum.chat;

import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.AtomicFile;
import java.io.File;
import java.io.FileOutputStream;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import java.util.Arrays;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

final class WalletVault {
    private static final String ALIAS="aurum-mobile-devnet-v01";
    private final AtomicFile file;
    WalletVault(File root){file=new AtomicFile(new File(root,"wallet.enc"));}
    boolean exists(){
        File base=file.getBaseFile();
        return base.exists()
            || new File(base.getPath()+".bak").exists()
            || new File(base.getPath()+".new").exists();
    }
    private SecretKey key(boolean create) throws Exception {
        KeyStore ks=KeyStore.getInstance("AndroidKeyStore");ks.load(null);
        if(ks.containsAlias(ALIAS))return (SecretKey)ks.getKey(ALIAS,null);
        if(!create)throw new IllegalStateException("Keystore key unavailable; restore from your backup on a separate installation.");
        KeyGenerator g=KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES,"AndroidKeyStore");
        g.init(new KeyGenParameterSpec.Builder(ALIAS,KeyProperties.PURPOSE_ENCRYPT|KeyProperties.PURPOSE_DECRYPT)
          .setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build());return g.generateKey();
    }
    synchronized void save(String words)throws Exception{
        if(exists())throw new IllegalStateException("Wallet already exists; no overwrite allowed");
        Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.ENCRYPT_MODE,key(true));
        byte[] plain=words.getBytes(StandardCharsets.UTF_8);byte[] encrypted;
        try{encrypted=c.doFinal(plain);}finally{Arrays.fill(plain,(byte)0);}
        byte[] iv=c.getIV();if(iv.length!=12)throw new IllegalStateException("Unexpected IV");
        FileOutputStream out=file.startWrite();try{out.write(1);out.write(iv);out.write(encrypted);file.finishWrite(out);}catch(Exception e){file.failWrite(out);throw e;}
    }
    synchronized String load()throws Exception{
        byte[] raw=file.readFully();if(raw.length<30||raw.length>4096||raw[0]!=1)throw new IllegalStateException("Wallet storage invalid");
        Cipher c=Cipher.getInstance("AES/GCM/NoPadding");c.init(Cipher.DECRYPT_MODE,key(false),new GCMParameterSpec(128,Arrays.copyOfRange(raw,1,13)));
        byte[] plain=c.doFinal(raw,13,raw.length-13);try{return new String(plain,StandardCharsets.UTF_8);}finally{Arrays.fill(plain,(byte)0);}
    }
}
