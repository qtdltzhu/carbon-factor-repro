"""Fresh local, loopback QBFT network controller. Reads public fixture allocations only."""
import argparse
import datetime
import hashlib
import json
import os
import re
import socket
import statistics
import shutil
import subprocess
import tempfile
import time
from pathlib import Path
from urllib.request import Request, urlopen

PAPER=Path('@RUNS@/第三批实验_E10-E11_20261115')
PUB=PAPER/'网络'
TMP=Path('@NETWORK@')
RELEASE=Path('@WORK@')/'verified-release/besu-26.11.0'
JAVA=Path('@JAVA@')
HEX=re.compile(r'^[0-9a-fA-F]+$')
def utc():return datetime.datetime.now(datetime.timezone.utc).isoformat()
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def load(p):return json.loads(p.read_text(encoding='utf-8-sig'))
def write(p,v):
    p.parent.mkdir(parents=True,exist_ok=True)
    p.write_text(json.dumps(v,ensure_ascii=False,indent=2)+'\n',encoding='utf-8')
def rpc(port,method,params=None):
    q=Request(f'http://127.0.0.1:{port}',data=json.dumps({'jsonrpc':'2.0','id':1,'method':method,'params':[] if params is None else params}).encode(),headers={'Content-Type':'application/json'})
    with urlopen(q,timeout=5) as r:out=json.loads(r.read())
    if 'error' in out:raise RuntimeError(f"{method}: {out['error']}")
    return out['result']
def hx(s,n):
    s=str(s).removeprefix('0x')
    if len(s)!=n or not HEX.fullmatch(s): raise ValueError('unexpected hex width or character')
    return '0x'+s.lower()
def word(s):return hx(str(s).removeprefix('0x').rjust(64,'0'),64)
def quantity(v):
    if isinstance(v,int):n=v
    else:n=int(v,16) if str(v).startswith('0x') else int(v)
    if n<0:raise ValueError('negative allocation')
    return hex(n)
def normalize(data):
    accounts={}
    for a,v in data.items():
        address=hx(a,40)
        if not isinstance(v,dict) or not set(v).issubset({'nonce','code','balance','storage'}):raise ValueError('non-public or unknown allocation field')
        q={'balance':quantity(v.get('balance',0))}
        if 'nonce' in v:q['nonce']=quantity(v['nonce'])
        code=str(v.get('code','')).removeprefix('0x')
        if code:
            if len(code)%2 or not HEX.fullmatch(code):raise ValueError('bad contract bytecode')
            q['code']='0x'+code.lower()
        if v.get('storage'):q['storage']={word(k):word(val) for k,val in v['storage'].items()}
        accounts[address]=q
    return accounts
def enclaves(mode):
    return ((2026111502,38645,38403) if mode=='rehearsal' else (2026111503,38545,38303))
def prepare(mode,attempt,paths):
    assert re.fullmatch(r'[a-z0-9-]+',attempt)
    chain,port,p2p=enclaves(mode); private=TMP/f'{mode}-{attempt}'; out=PUB/mode/attempt
    if out.exists() or private.exists():raise FileExistsError('fresh attempt required')
    out.mkdir(parents=True)
    import nodeid;nodeid.make(private,out/'validators-public.json')
    ia=load(out/'validators-public.json');alloc={};src=[]
    if mode=='formal' and not paths:raise ValueError('no formal public allocations')
    for p in paths:
        obj=load(p); entries=normalize(obj.get('alloc',obj))
        for address,fields in entries.items():
            if address in alloc and fields!=alloc[address]:raise ValueError(f'inconsistent prestate {address}')
            alloc[address]=fields
        src.append({'name':p.name,'sha256':sha(p),'accounts':len(entries)})
    if mode=='rehearsal' and not paths:
        # This one isolated node's temporary test identity may perform a no-op self-transfer for a gas-envelope check.
        alloc=normalize({ia['validators'][0]['address']:{'balance':hex(10**22)}})
    cfg={'chainId':chain,'berlinBlock':0,'londonBlock':0,'shanghaiTime':0,
         'zeroBaseFee':True,'qbft':{'blockperiodseconds':2,'epochlength':30000,'requesttimeoutseconds':4,'pertxgaslimit':30000000}}
    gen={'config':cfg,'nonce':'0x0','timestamp':hex(int(time.time())-5),'gasLimit':hex(30000000),'difficulty':'0x1',
         'mixHash':'0x63746963616c2062797a616e74696e65206661756c7420746f6c6572616e6365','coinbase':'0x'+'00'*20,'extraData':ia['extraData'],
         'baseFeePerGas':'0x0','alloc':dict(sorted(alloc.items()))}
    write(out/'genesis.json',gen)
    net={'mode':mode,'attempt':attempt,'chain_id':chain,'rpc_first':port,'p2p_first':p2p,'public_sources':src,'genesis_sha256':sha(out/'genesis.json'),
         'accounts':len(alloc),'accounts_with_code':sum('code' in a for a in alloc.values()),'storage_words':sum(len(a.get('storage',{})) for a in alloc.values()),
         'fork':'Shanghai at timestamp 0; Berlin/London at block 0; no Cancun/Osaka schedule','block_gas_limit':30000000,'consensus_per_tx_limit':30000000,'intent':'same Besu official release on four independent local processes; no prior database or node identity','created':utc()}
    write(out/'config-public.json',net)
    for i,node in enumerate(ia['validators']):
        peers=[f"enode://{o['node_public_key']}@127.0.0.1:{p2p+k}" for k,o in enumerate(ia['validators']) if k!=i]
        write(private/f'node{i+1}'/'static-nodes.json',peers)
    return private,out
def command(mode,attempt,i):
    chain,first,p2p=enclaves(mode);d=TMP/f'{mode}-{attempt}'/f'node{i+1}';g=PUB/mode/attempt/'genesis.json'
    official=next(x for x in (RELEASE/'bin/besu.bat').read_text(encoding='utf-8').splitlines() if x.lower().startswith('set default_jvm_opts='))
    defaults=[s.replace('%~dp0..',str(RELEASE)) for s in re.findall(r'"([^"]+)"',official)]
    common=[*defaults,'-Xms192m','-Xmx768m','-XX:ActiveProcessorCount=3',f'-javaagent:{TMP/"lifecycle/lifecycle.jar"}={d/"request-normal-stop"}','-cp',str(RELEASE/'lib/*'),'org.hyperledger.besu.Besu']
    return [str(JAVA),*common,'--profile=ENTERPRISE',f'--data-path={d}',f'--genesis-file={g}',f'--network-id={chain}',
            f'--p2p-port={p2p+i}','--p2p-host=127.0.0.1','--p2p-interface=127.0.0.1','--nat-method=NONE','--discovery-enabled=false',f'--static-nodes-file={d/"static-nodes.json"}',
            '--rpc-http-enabled','--rpc-http-host=127.0.0.1',f'--rpc-http-port={first+i}',
            '--rpc-http-api=ETH,NET,WEB3,ADMIN,QBFT,TRACE,DEBUG','--host-allowlist=127.0.0.1,localhost',
            '--min-gas-price=0','--tx-pool-min-gas-price=0','--target-gas-limit=30000000','--rpc-gas-cap=30000000',
            '--sync-mode=FULL','--logging=INFO']
def start(mode,attempt):
    p=TMP/f'{mode}-{attempt}';out=PUB/mode/attempt
    _,rpc0,peer0=enclaves(mode)
    assert (out/'config-public.json').is_file() and not (p/'owned.json').exists()
    for port in [rpc0+i for i in range(4)]+[peer0+i for i in range(4)]:
        with socket.socket() as s:s.bind(('127.0.0.1',port))
    owned=[];public=[]
    for i in range(4):
        cmd=command(mode,attempt,i); nd=p/f'node{i+1}'
        with (nd/'stdout.log').open('xb') as sout,(nd/'stderr.log').open('xb') as serr:
            job=subprocess.Popen(cmd,cwd=str(RELEASE),stdin=subprocess.DEVNULL,stdout=sout,stderr=serr,creationflags=subprocess.CREATE_NO_WINDOW)
        owned.append({'pid':job.pid,'data_path':str(nd),'node':i+1}); write(p/'owned.json',owned)
        public.append({'node':i+1,'pid':job.pid,'started_utc':utc(),'rpc_port':rpc0+i,'p2p_port':peer0+i,'args':[a for a in cmd if not a.startswith('--data-path=')]})
    write(out/'launch-public.json',public)
    print(mode,attempt,'started',[r['pid'] for r in owned],flush=True)
def health(mode,attempt):
    chain,first,p2p=enclaves(mode);out=PUB/mode/attempt;val=load(out/'validators-public.json')['validators'];want={r['address'].lower() for r in val}
    start=time.monotonic(); last=None
    while time.monotonic()-start<110:
        try:
            heads=[int(rpc(first+i,'eth_blockNumber'),16) for i in range(4)]
            peers=[int(rpc(first+i,'net_peerCount'),16) for i in range(4)]
            if min(heads)>=5 and min(peers)>=3:break
        except Exception as e:last=type(e).__name__+': '+str(e)
        time.sleep(1)
    else:
        write(out/'health-failed.json',{'status':'not_healthy','last_rpc_error':last,'when':utc()})
        raise RuntimeError(f'health failed, last {last}')
    height=min(heads);blockhex=hex(height)
    names=[]; observed=[]
    for i in range(4):
        port=first+i; version=rpc(port,'web3_clientVersion'); validators=rpc(port,'qbft_getValidatorsByBlockNumber',[blockhex]);blk=rpc(port,'eth_getBlockByNumber',[blockhex,False]);gen=rpc(port,'eth_getBlockByNumber',['0x0',False])
        nid=rpc(port,'admin_nodeInfo');pids=rpc(port,'admin_peers');ids={str(v.get('id','')).removeprefix('0x') for v in pids}
        assert '26.11.0' in version and 'RC' not in version.upper() and int(rpc(port,'eth_chainId'),16)==chain and {v.lower() for v in validators}==want
        assert len(ids)==len(pids)==3 and all('127.0.0.1' in str(v.get('network')) for v in pids)
        assert str(nid['id']).removeprefix('0x').lower()==val[i]['node_public_key'].lower()
        assert {x.lower() for x in ids}=={x['node_public_key'].lower() for k,x in enumerate(val) if k!=i}
        names.append(version);observed.append({'port':port,'client':version,'peers':len(ids),'peer_ids':sorted(ids),'self':nid.get('id'),'validators':validators,'block':blk['hash'],'genesis':gen['hash'],'state_root':blk['stateRoot']})
    assert len({r['block'] for r in observed})==len({r['genesis'] for r in observed})==1
    headers=[]
    for n in range(max(0,height-5),height+1):
        b=rpc(first,'eth_getBlockByNumber',[hex(n),False]); headers.append({key:b.get(key) for key in ('number','hash','parentHash','timestamp','gasLimit','baseFeePerGas','withdrawalsRoot','stateRoot')})
    assert all(int(b['gasLimit'],16)==30000000 for b in headers) and all(b['baseFeePerGas']=='0x0' for b in headers)
    deltas=[int(b['timestamp'],16)-int(a['timestamp'],16) for a,b in zip(headers,headers[1:]) if int(a['number'],16)>0]
    assert all(x>=2 for x in deltas)
    report={'status':'pass','captured_utc':utc(),'client_versions':names,'common_height':height,'common_hash':observed[0]['block'],'genesis_hash':observed[0]['genesis'],
            'nodes':observed,'public_block_headers':headers,'observed_block_deltas_seconds_excluding_genesis_gap':deltas,'median_block_period_seconds':statistics.median(deltas),'state':'live'}
    write(out/'health-public.json',report);print(mode,'healthy',height,'four peers sets=3','delta',deltas,flush=True)
