"""Private work area for a single local experiment. Never place it inside the checkout."""
import os,sys,json,hashlib,subprocess,shutil,time,zipfile
from pathlib import Path
HERE=Path(__file__).resolve().parent
ROOT=HERE.parent
W=Path(os.environ['BESU_RUN']).resolve()
if W.is_relative_to(ROOT):
    raise ValueError('Choose BESU_RUN outside the repository')
if os.name!='nt' or not __debug__:
    raise RuntimeError('Requires Windows and Python assertions')
R=W/'src'
S=R/'paper-experiments/v2-besu'
B=S/'batch3v12'
F=S/'batch4v12'
O=W/'runs'
C=O/'第三批实验_E10-E11_20261115'
D=O/'第四批实验_E12_20261115'
P=W/'private'
N=P/'network'
J=Path(os.environ['JAVA_HOME']).resolve()/'bin'
SHA='a3c947c33afc7eb7e1c1688c7122334d6258bfdca0fec64fedbe0d007b5978d1'
def read(f):return f.read_text(encoding='utf-8-sig')
def load(f):return json.loads(f.read_bytes())
def save(f,v):
    f.parent.mkdir(exist_ok=True,parents=True)
    f.write_text(json.dumps(v,ensure_ascii=False,indent=2),encoding='utf8')
def run(*cmd,cwd=R,**kw):
    print(Path(cmd[0]).name,*cmd[1:3],flush=True)
    subprocess.run(cmd,check=True,cwd=cwd,**kw)
def go(out,src):
    run('go','build','-mod=readonly','-o',str(out),'./'+src.relative_to(R).as_posix())
def env():
    os.environ.update(GOWORK='off',GOARCH='amd64',CGO_ENABLED='0',GOMAXPROCS='3',TEMP=str(P),TMP=str(P),LOCALAPPDATA=str(P),PYTHONUTF8='1',NO_PROXY='localhost,127.0.0.1')
def setup():
    import argparse
    sys.path.insert(0,str(ROOT))
    from offline import load_panel
    ap=argparse.ArgumentParser()
    ap.add_argument('--panel',type=Path)
    ap.add_argument('--zip',type=Path,required=True)
    args=ap.parse_args()
    vals=load_panel(args.panel)
    if '0.8.34+commit.80d5c536' not in subprocess.check_output(['solc','--version'],text=True):
        raise ValueError('Use solc 0.8.34')
    if hashlib.sha256(args.zip.read_bytes()).hexdigest()!=SHA:
        raise ValueError('Besu 26.11.0 ZIP checksum mismatch')
    W.mkdir(parents=True,exist_ok=False)
    with zipfile.ZipFile(args.zip) as z:
        d=W/'verified-release'
        assert all((d/n).resolve().is_relative_to(d.resolve()) for n in z.namelist())
        z.extractall(d)
    save(W/'02_发行文件验证.json',dict(observed_sha256=SHA))
    N.mkdir(parents=True)
    for x in [C/'B0',C/'对照',D/'夹具',D/'采集',C/'网络',D/'网络',R/'contracts/solidity']:x.mkdir(parents=True,exist_ok=True)
    for k in ['go.mod','go.sum']:shutil.copyfile(HERE/k,R/k)
    for f in (ROOT/'contracts').glob('*.sol'):shutil.copyfile(f,R/'contracts/solidity'/f.name)
    for f in (HERE/'drivers').rglob('*'):
        if f.suffix not in ('.py','.go','.java','.sol'):continue
        dest=S/f.relative_to(HERE/'drivers')
        dest.parent.mkdir(exist_ok=True,parents=True)
        dest.write_text(read(f).replace('@RUNS@',O.as_posix()).replace('@JAVA@',(J/'java.exe').as_posix()).replace('@NETWORK@',N.as_posix()).replace('@WORK@',W.as_posix()),encoding='utf8')
    env()
    lifecycle=N/'lifecycle';lifecycle.mkdir()
    run(J/'javac.exe','-d',str(lifecycle),str(B/'network/LifecycleAgent.java'))
    (lifecycle/'manifest.txt').write_text('Premain-Class: LifecycleAgent\n\n',encoding='ascii')
    run(J/'jar.exe','cfm','lifecycle.jar','manifest.txt','LifecycleAgent.class',cwd=lifecycle)
    run(sys.executable,'-B',B/'b0/build.py')
    save(C/'B0/build/values.json',[vals[(4+i)%93]['Value'] for i in range(200)])
    go(P/'gas.exe',B/'b0')
    save(W/'inputs.json',dict(created=time.time(),mode='panel' if args.panel else 'synthetic',first=5))
    run(sys.executable,'-B',HERE/'locked.py')
    run(sys.executable,'-B',HERE/'seed.py')
    run(sys.executable,'-B',HERE/'load_prepare.py')
    save(W/'ready.json',dict(complete=True,utc=time.time()))
if __name__=='__main__':setup()

