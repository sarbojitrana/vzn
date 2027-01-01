"""Checks vzn in a real terminal: keys, Ctrl-C, and programs that take over the screen.

Build bin/vzn first. Needs vim. Run: python3 test/terminal.py
"""
import fcntl, os, pty, re, select, shutil, struct, sys, tempfile, termios, time

V = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "bin", "vzn")
H = tempfile.mkdtemp()  # HOME for the test
os.makedirs(H + "/docs")
for name, text in {".vznrc": "export GREETING=hello\n", "docs/my file": "inside\n"}.items():
    with open(f"{H}/{name}", "w") as f:
        f.write(text)

class T:
    def __init__(s,term='xterm'):
        s.pid,s.fd=pty.fork()
        if s.pid==0:
            os.chdir(H); os.execve(V,[V],{'HOME':H,'USER':'me','PATH':'/usr/bin:/bin','TERM':term})
        fcntl.ioctl(s.fd,termios.TIOCSWINSZ,struct.pack('HHHH',24,80,0,0)); s.b=s.raw=''
    def until(s,w,t=8):
        end=time.time()+t
        while w not in s.b:
            if time.time()>end: print('FAIL waiting for',repr(w),'have',repr(s.b[-500:])); os.kill(s.pid,9); sys.exit(1)
            if select.select([s.fd],[],[],.1)[0]: d=os.read(s.fd,65536).decode(errors='replace'); s.raw+=d; s.b=re.sub('\x1b\\[\\?2004l|\x1b][^\x07]*\x07','',s.b+d)
        i=s.b.index(w)+len(w); r,s.b=s.b[:i],s.b[i:]; return r
    def send(s,x): os.write(s.fd,x.encode())
    def end(s): return os.waitstatus_to_exitcode(os.waitpid(s.pid,0)[1])
ON='\x1b[?2004h\x1b[7m%'; t=T(); t.until(ON)
def run(x,want=None):
    t.send(x); r=t.until('\r\n'+want) if want else ''; return r+t.until(ON)
run('echo $GREETING\r','hello\r\n'); print('ok .vznrc')
run('echo ab\x1b[Dx\r','axb\r\n'); print('ok arrows')
run('\x1b[A\x7f!\r','ax!\r\n'); print('ok up + edit')
run('cat do\tmy\t\r','inside\r\n'); print('ok tab, tab (folder, then a name with a space)')
t.send('sleep 30; echo NEXT\r'); t.until('\r\n'); time.sleep(.5); s=time.time(); t.send('\x03'); r=t.until(ON); assert '\nNEXT' not in r and time.time()-s<2; print('ok ctrl-c stops the line')
run('echo st=$?\r','st=130\r\n'); print('ok status')
t.send('half\x03'); t.until('^C\r\n'); t.until(ON); run('echo fine\r','fine\r\n'); print('ok ctrl-c at the prompt')
run('sleep 1; echo AFTER\r\x1a','AFTER\r\n'); print('ok ctrl-z ignored')
t.send('vim -u NONE x\r'); time.sleep(1); t.send('ihi there\x1b:wq\r'); t.until(ON); run('cat x\r','hi there\r\n'); print('ok vim')
run('sleep 1\recho typed early\r','typed early\r\n'); print('ok typing ahead')
t.send('read-nothing; cat\r'); time.sleep(.4); t.send('to cat\n\x04'); t.until('to cat\r\nto cat\r\n'); t.until(ON); print('ok programs still get normal input')
t.send("stty raw -echo; /bin/sh -c 'kill -9 $$'\r"); t.until(ON); run('stty -a | grep -o " icanon"\r',' icanon\r\n'); print('ok terminal repaired after a killed program')
t.send('\x1b[200~echo one\necho two\x1b[201~'); time.sleep(.4); t.send('\r'); t.until('\r\none\r\ntwo\r\n'); t.until(ON); print('ok paste waits for enter')
t.send('cd "docs"; echo out; false\r'); t.until('\r\nout\r\n'); t.until(ON); assert re.search('\x1b]133;C\x07out\r\n\x1b]133;D;1\x07\x1b]7;file://[^\x07]*/docs\x07.*\x1b]133;A\x07',t.raw), repr(t.raw[-400:]); run('cd\r'); print('ok folder and command marks')
t.send('exit\r'); assert t.end()==0; print('ok exit')
assert 'echo fine\n' in open(H+'/.vzn_history').read()
t=T(); t.until(ON); run('\x12fine\r','fine\r\n'); print('ok history survives a restart, ctrl-r')
t.send('\x04'); assert t.end()==0; print('ok ctrl-d')
t=T('dumb'); t.until('$ '); t.send('echo plain\n'); r=t.until('plain\r\nplain\r\n'); assert '\x1b' not in t.raw; t.send('exit\n'); assert t.end()==0; print('ok simple terminals')
shutil.rmtree(H)
