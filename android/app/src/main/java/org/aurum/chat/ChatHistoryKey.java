package org.aurum.chat;

import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.AtomicFile;
import android.util.Base64;
import java.io.File;
import java.io.FileOutputStream;
import java.security.KeyStore;
import java.security.SecureRandom;
import java.util.Arrays;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

final class ChatHistoryKey {
    private static final String ALIAS="aurum-chat-history-v05";
    private static final byte[] AAD="AURUM Android chat history key v05".getBytes(java.nio.charset.StandardCharsets.UTF_8);
    static synchronized String load(File root)throws Exception {
        File dir=new File(root,"history-v05");
        if(!dir.isDirectory()&&!dir.mkdirs())throw new IllegalStateException("History directory unavailable");
        AtomicFile file=new AtomicFile(new File(dir,"key.enc"));
        KeyStore ks=KeyStore.getInstance("AndroidKeyStore");ks.load(null);
        boolean exists=file.getBaseFile().exists()||new File(dir,"key.enc.bak").exists();
        SecretKey key;
        if(ks.containsAlias(ALIAS)){key=(SecretKey)ks.getKey(ALIAS,null);if(key==null)throw new IllegalStateException("History keystore unavailable");}
        else {if(exists)throw new IllegalStateException("History keystore key missing");String[] entries=dir.list();if(entries==null||entries.length!=0)throw new IllegalStateException("History key missing");KeyGenerator g=KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES,"AndroidKeyStore");g.init(new KeyGenParameterSpec.Builder(ALIAS,KeyProperties.PURPOSE_ENCRYPT|KeyProperties.PURPOSE_DECRYPT).setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build());key=g.generateKey();}
        Cipher c=Cipher.getInstance("AES/GCM/NoPadding");byte[] plain=null;
        try {
            if(exists){if(file.getBaseFile().length()>128)throw new IllegalStateException("History key invalid");byte[] raw=file.readFully();if(raw.length!=61||raw[0]!=1)throw new IllegalStateException("History key invalid");c.init(Cipher.DECRYPT_MODE,key,new GCMParameterSpec(128,raw,1,12));c.updateAAD(AAD);plain=c.doFinal(raw,13,48);}
            else {String[] entries=dir.list();if(entries==null||entries.length!=0)throw new IllegalStateException("History key missing; no reset");plain=new byte[32];new SecureRandom().nextBytes(plain);c.init(Cipher.ENCRYPT_MODE,key);c.updateAAD(AAD);byte[] encrypted=c.doFinal(plain);byte[] iv=c.getIV();if(iv.length!=12||encrypted.length!=48)throw new IllegalStateException("Unexpected encrypted key");FileOutputStream out=file.startWrite();try{out.write(1);out.write(iv);out.write(encrypted);file.finishWrite(out);}catch(Exception e){file.failWrite(out);throw e;}}
            if(plain.length!=32)throw new IllegalStateException("Invalid history key");return Base64.encodeToString(plain,Base64.NO_WRAP);
        }finally{if(plain!=null)Arrays.fill(plain,(byte)0);}
    }
}
