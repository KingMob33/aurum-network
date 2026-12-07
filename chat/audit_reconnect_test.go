package main
import ("context"; "encoding/json"; "io"; "log"; "os"; "path/filepath"; "strings"; "testing"; "time"; "github.com/libp2p/go-libp2p"; "github.com/libp2p/go-libp2p/core/host"; "github.com/libp2p/go-libp2p/core/network"; "github.com/libp2p/go-libp2p/core/peer"; relayservice "github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/relay"; "github.com/libp2p/go-libp2p/p2p/security/noise"; "github.com/libp2p/go-libp2p/p2p/transport/tcp"; ma "github.com/multiformats/go-multiaddr")
type auditReserveLog struct { lines chan string }
func (w auditReserveLog) Write(p []byte)(int,error){select {case w.lines <- string(p): default:}; return len(p),nil}
func TestReserveAfterDynamicRegistration(t *testing.T) {
ctx,cancel:=context.WithTimeout(context.Background(),60*time.Second); defer cancel()
r,err:=libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"),libp2p.Transport(tcp.NewTCPTransport),libp2p.Security(noise.ID,noise.New)); if err!=nil {t.Fatal(err)}; defer r.Close()
path:=filepath.Join(t.TempDir(),"registry.json"); acl:=RegistryACL{Path:path}
rs,err:=relayservice.New(r,relayservice.WithACL(acl)); if err!=nil {t.Fatal(err)}; defer rs.Close()
ri:=peer.AddrInfo{ID:r.ID(),Addrs:r.Addrs()}
ra,err:=ma.NewMultiaddr(r.Addrs()[0].String()+"/p2p/"+r.ID().String()); if err!=nil {t.Fatal(err)}
g,err:=newRelayOnlyGater(ra); if err!=nil {t.Fatal(err)}
newClient:=func() host.Host {h,e:=libp2p.New(libp2p.NoListenAddrs,libp2p.EnableRelay(),libp2p.Transport(tcp.NewTCPTransport),libp2p.Security(noise.ID,noise.New),libp2p.ConnectionGater(g),libp2p.AddrsFactory(noAdvertisedAddrs)); if e!=nil {t.Fatal(e)}; return h}
a,b:=newClient(),newClient(); defer a.Close(); defer b.Close()
write:=func(entries map[string]int64){raw,e:=json.Marshal(entries); if e!=nil {t.Fatal(e)}; if e=os.WriteFile(path,raw,0600); e!=nil {t.Fatal(e)}}
write(map[string]int64{b.ID().String():time.Now().Add(time.Hour).Unix()})
if acl.AllowReserve(a.ID(),nil){t.Fatal("unexpected authorization")}
lines:=make(chan string,128); old:=log.Writer(); log.SetOutput(io.MultiWriter(old,auditReserveLog{lines})); defer log.SetOutput(old)
wait:=func(want string){t.Helper(); timer:=time.NewTimer(30*time.Second); defer timer.Stop(); for {select {case line:= <-lines: if strings.Contains(line,want){t.Log(strings.TrimSpace(line)); return}; case <-timer.C: t.Fatalf("missing log: %s",want)}}}
app:= &App{h:a,relay:&ri,relayAddr:ra,own:&Cert{Expiry:time.Now().Add(time.Minute)}}
go app.reserve()
wait("PERMISSION_DENIED"); t.Log("INITIAL DENIAL: PASS")
write(map[string]int64{a.ID().String():time.Now().Add(time.Hour).Unix(),b.ID().String():time.Now().Add(time.Hour).Unix()})
wait("Relay reservation OK"); t.Log("AUTOMATIC RESERVATION: PASS")
a.SetStreamHandler("/aurum/test/reconnect",func(s network.Stream){defer s.Close(); if !isCircuit(s.Conn().RemoteMultiaddr()){s.Reset();return}; io.WriteString(s,"OK")})
route,err:=ma.NewMultiaddr(ra.String()+"/p2p-circuit/p2p/"+a.ID().String()); if err!=nil {t.Fatal(err)}
dest,err:=peer.AddrInfoFromP2pAddr(route); if err!=nil {t.Fatal(err)}
if err=b.Connect(ctx,ri); err!=nil {t.Fatal(err)}
ctx=network.WithAllowLimitedConn(ctx,"audit-reconnect"); if err=b.Connect(ctx,*dest); err!=nil {t.Fatal(err)}
s,err:=b.NewStream(ctx,a.ID(),"/aurum/test/reconnect"); if err!=nil {t.Fatal(err)}; defer s.Close()
if !isCircuit(s.Conn().RemoteMultiaddr()){t.Fatal("non-circuit stream")}
if err=s.SetReadDeadline(time.Now().Add(5*time.Second)); err!=nil {t.Fatal(err)}
reply,err:=io.ReadAll(io.LimitReader(s,16)); if err!=nil || string(reply)!="OK" {t.Fatalf("message failed: %q %v",reply,err)}
t.Log("RELAY MESSAGE WITHOUT RESTART: PASS")
}
