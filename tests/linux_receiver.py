import socket
import os,subprocess as sp,sys,tempfile,pathlib,time,select,threading,dbus,dbus.service
from dbus.mainloop.glib import DBusGMainLoop
from gi.repository import GLib
DBusGMainLoop(set_as_default=True)
service="org.freedesktop.Notifications"
bus=dbus.SessionBus()
name=dbus.service.BusName(service,bus)
events=[]
class Mock(dbus.service.Object):
 @dbus.service.method(service,in_signature='',out_signature='as')
 def GetCapabilities(self):return ['actions']
 @dbus.service.method(service,in_signature='susssasa{sv}i',out_signature='u')
 def Notify(self,app,repl,icon,title,body,buttons,hints,timeout):
  assert list(buttons)==['open','Open','copy','Copy','ignore','Ignore']
  assert 'private' not in body+title and 'example.org' in body
  events.append(str(body));n=len(events)
  GLib.timeout_add(80,lambda:self.ActionInvoked(n,['copy','open','ignore','copy'][n-1]))
  return n
 @dbus.service.method(service,in_signature='u',out_signature='')
 def CloseNotification(self,i):pass
 @dbus.service.signal(service,signature='us')
 def ActionInvoked(self,i,cmd):pass
mock=Mock(name,'/org/freedesktop/Notifications')
loop=GLib.MainLoop();threading.Thread(target=loop.run,daemon=True).start()
def read(p):
 assert select.select([p],[],[],10)[0]
 s=p.readline().strip()
 assert s
 return s
exe=os.path.abspath(sys.argv[1])
with tempfile.TemporaryDirectory() as root:
 d=pathlib.Path(root)
 opener=d/'xdg-open'
 opener.write_text('#!/bin/sh\ntest -z "$BROWSER" || exit 2\nprintf %s "$1" > "$HOME/opened"\n')
 opener.chmod(0o700)
 def env(role):
  home=d/role;home.mkdir(exist_ok=True)
  return dict(os.environ,HOME=str(home),XDG_DATA_HOME=str(home/'data'),PATH=root+':'+os.environ['PATH'],BROWSER=exe)
 receiver=env('receiver');sender=env('sender')
 p=sp.Popen([exe,'pair','test'],env=receiver,stdout=sp.PIPE)
 code=read(p.stdout)
 ip=sp.check_output(['tailscale','ip','-4']).decode().strip()
 sp.run([exe,'connect',ip],input=code,check=True,env=sender,timeout=10)
 assert p.wait(5)==0
 def send(n):
  raw='https://example.org/private?i='+str(n)
  sp.run([exe,raw] if n==1 else [exe,'send',raw],env=sender,check=True,timeout=10)
  return raw
 for args in [[],['--terminal']]:
  p=sp.Popen([exe,'receive']+args,env=receiver,stdin=sp.PIPE,stdout=sp.PIPE,stderr=sp.PIPE,text=True)
  try:
   ready=read(p.stderr);print(ready,flush=True)
   assert 'ready' in ready
   def busy_link():
    with socket.socket() as sock:
     sock.bind(('127.0.0.1',0))
     sock.listen()
     port=sock.getsockname()[1]
     raw=f'https://example.org/private?redirect_uri=http://127.0.0.1:{port}/cb&state=private'
     sp.run([exe,raw],env=sender,check=True,timeout=10)
     return raw,f'Port {port} busy · Callback not forwarded'
   if args:
    raw=send(4)
    line=read(p.stderr)
    assert 'private' not in line and 'example.org' in line
    p.stdin.write('show 1\n');p.stdin.flush()
    assert read(p.stdout)==raw
    raw,warning=busy_link()
    line=read(p.stderr)
    assert warning in line and 'private' not in line
    p.stdin.write('show 2\n');p.stdin.flush()
    assert read(p.stdout)==raw
    print('Terminal and busy callback delivery OK')
   else:
    copied=send(1);time.sleep(.4)
    assert sp.check_output(['xclip','-selection','clipboard','-o'],timeout=3).decode()==copied
    opened=send(2);time.sleep(.4)
    send(3);time.sleep(.4)
    assert (d/'receiver/opened').read_text()==opened and len(events)==3
    assert sp.check_output(['xclip','-selection','clipboard','-o'],timeout=3).decode()==copied
    raw,warning=busy_link();time.sleep(.4)
    assert len(events)==4 and warning in events[-1]
    assert sp.check_output(['xclip','-selection','clipboard','-o'],timeout=3).decode()==raw
    print('D-Bus, clipboard, open, ignore and busy callback delivery OK')
  finally:
   p.terminate();p.wait()
loop.quit()
