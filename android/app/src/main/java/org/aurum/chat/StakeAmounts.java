package org.aurum.chat;
import java.math.BigDecimal;
import java.math.RoundingMode;
final class StakeAmounts {
    static BigDecimal uint(String s) { if(!s.matches("0|[1-9][0-9]{0,19}")) throw new IllegalArgumentException(); return new BigDecimal(s); }
    static BigDecimal decimal(String s) { if(!s.matches("(?:0|[1-9][0-9]{0,19})(?:\\.[0-9]{1,18})?(?:E-(?:[1-9]|1[0-8]))?")) throw new IllegalArgumentException(); BigDecimal n=new BigDecimal(s); if(n.scale()>18 || n.precision()-n.scale()>20)throw new IllegalArgumentException();return n; }
    static String aur(BigDecimal n) { return n.movePointLeft(8).setScale(8,RoundingMode.DOWN).toPlainString()+" AUR"; }
    static String percent(String s) { BigDecimal n=decimal(s); if(n.compareTo(BigDecimal.ONE)>0)throw new IllegalArgumentException();return n.movePointRight(2).stripTrailingZeros().toPlainString()+"%"; }
    static void equal(BigDecimal a,BigDecimal b) { if(a.compareTo(b)!=0)throw new IllegalArgumentException(); }
}
