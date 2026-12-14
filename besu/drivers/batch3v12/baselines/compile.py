from pathlib import Path
import json,subprocess,hashlib,re
src=Path(__file__).resolve().parent;repo=src.parents[3];base=repo/'contracts/solidity'
out=Path('@RUNS@/第三批实验_E10-E11_20261115/对照/build');out.mkdir(exist_ok=True)
sources={p.name:{'content':p.read_text(encoding='utf8')} for p in [base/'AuthorityGovernorV2.sol',base/'FactorRegistryV2.sol',base/'CarbonMatcherV2.sol',base/'G1Safe.sol']}
settings={'evmVersion':'shanghai','viaIR':True,'optimizer':{'enabled':True,'runs':200},'outputSelection':{'*':{'*':['abi','evm.bytecode.object','evm.deployedBytecode.object']}}}
cmd=['solc','--standard-json'];p=subprocess.run(cmd,input=json.dumps({'language':'Solidity','sources':sources,'settings':settings}).encode(),capture_output=True,check=True)
r=json.loads(p.stdout);errors=[e for e in r.get('errors',[]) if e['severity']=='error'];assert not errors,errors
for n in ('AuthorityGovernorV2','G1Safe','CarbonMatcherV2','FactorRegistryV2'):
    raw=r['contracts'][n+'.sol'][n];(out/(n+'.abi')).write_text(json.dumps(raw['abi']),encoding='utf8')
    for suffix,k in [('bin','bytecode'),('runtime','deployedBytecode')]: (out/(n+'.'+suffix)).write_text(raw['evm'][k]['object'],encoding='ascii')
sha=lambda x:hashlib.sha256(x).hexdigest()
(out/'compiler.json').write_text(json.dumps({'solc':subprocess.check_output(['solc','--version']).decode().strip(),'settings':settings,
    'source':{n:sha(v['content'].encode()) for n,v in sources.items()},'bytecodes':{f.name:sha(f.read_bytes()) for f in out.glob('*.bin')}},indent=2),encoding='utf8')
print('Compiled G1-S and unchanged Governor/Matcher with Shanghai via-IR.')
