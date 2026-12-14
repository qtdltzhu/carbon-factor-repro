"""Generate NEW E12 identities (only public data in the workspace) and compile frozen business code."""
from pathlib import Path
import csv,hashlib,json,os,subprocess
from Crypto.Hash import keccak
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.hazmat.primitives import serialization

src=Path(__file__).resolve().parent;repo=src.parents[3];paper=Path('@RUNS@')
out=paper/'第四批实验_E12_20261115/夹具';art=out/'build';art.mkdir(exist_ok=True)
tmp=Path(os.environ['TEMP'])/'codex-local-experiments/batch4v12-fixtures-20261115';tmp.mkdir(parents=True,exist_ok=True)
third=paper/'第三批实验_E10-E11_20261115/B0';build0=third/'build'
def H(b):return '0x'+keccak.new(digest_bits=256,data=b).hexdigest()
def sha(p):return hashlib.sha256(p.read_bytes()).hexdigest()
def dump(f,v):f.write_text(json.dumps(v,indent=2,ensure_ascii=False)+'\n',encoding='utf8')
def org(n):
    for k in range(256):
        x=H(f'E12:synthetic organization:{n}:{k}'.encode())
        if 0 not in bytes.fromhex(x[2:]):return x
    raise ValueError(n)
def make(n):
    while True:
        key=ec.generate_private_key(ec.SECP256K1())
        b=key.public_key().public_bytes(serialization.Encoding.X962,serialization.PublicFormat.UncompressedPoint)[1:]
        addr=bytes.fromhex(H(b)[2:])[-20:]
        if 0 not in addr:break
    private[n]=f'{key.private_numbers().private_value:064x}';return '0x'+addr.hex()
private={};public={};cells=[]
for who in ('admin','proposer','reviewer','reg0','reg1','reg2','deployer'):
    public[who]={'address':make(who),'org':('0x'+'00'*32 if who in ('deployer','admin') else org(who))}
for r in range(6):
    phase='pilot' if r==0 else 'formal'
    for c in (10,50,100):
        for arm,depth in [('B0',1),('B0',200),('B2',0)]:
            alias=f'{phase}-r{r}-{arm}-c{c}-d{depth}';signer=make(alias);orgid=org(alias)
            public[alias]={'address':signer,'org':orgid};v={'key':alias,'phase':phase,'round':r,'arm':arm,'concurrency':c,'depth':depth,'key_alias':alias,'signer':signer,'org':orgid}
            cells.append(v)
            if arm=='B0':cells.append({**v,'arm':'READ','key':f'{phase}-r{r}-READ-c{c}-d{depth}'})
assert len(cells)==90 and len({v['signer'] for v in cells})==54 and len(private)==61
with (tmp/'new-signers.json').open('x',encoding='ascii') as file:json.dump(private,file)
del private
vals=json.loads((build0/'values.json').read_text());assert len(vals)==200
sources={n:{'content':(repo/'contracts/solidity'/n).read_text(encoding='utf8')} for n in ('AuthorityGovernorV2.sol','FactorRegistryV2.sol','CarbonMatcherV2.sol')}
sources['B2.sol']={'content':(src/'B2.sol').read_text(encoding='utf8')}
settings={'viaIR':True,'optimizer':{'enabled':True,'runs':200},'evmVersion':'shanghai','outputSelection':{'*':{'*':['abi','evm.bytecode.object','evm.deployedBytecode.object','evm.deployedBytecode.sourceMap','evm.deployedBytecode.immutableReferences','storageLayout'],'':['ast']}}}
inp={'language':'Solidity','sources':sources,'settings':settings};res=json.loads(subprocess.run(['solc','--standard-json'],input=json.dumps(inp).encode(),capture_output=True,check=True).stdout)
assert not [e for e in res.get('errors',[]) if e['severity']=='error']
dig={}
for n in ('AuthorityGovernorV2','FactorRegistryV2','CarbonMatcherV2','B2'):
    a=res['contracts'][n+'.sol'][n];(art/(n+'.abi')).write_text(json.dumps(a['abi']),encoding='utf8');(art/(n+'.bin')).write_text(a['evm']['bytecode']['object'],encoding='ascii')
    dump(art/(n+'.runtime.json'),a['evm']['deployedBytecode'])
    if n!='B2':
        assert (art/(n+'.bin')).read_bytes()==(build0/(n+'.bin')).read_bytes()
        assert json.loads((art/(n+'.abi')).read_text())==json.loads((build0/(n+'.abi')).read_text())
    dig[n]=sha(art/(n+'.bin'))
dump(art/'standard-input.json',inp);dump(art/'values.json',vals)
types=['bytes32','uint32','uint16','bytes32','uint64','uint256'];sel='0x'+H(f'matchAndCalculate({",".join(types)})'.encode())[2:10];assert sel=='0x7cc69dd6'
estimate='0x'+H(b'estimateEmission(uint32,uint16,bytes32,uint64,uint256)')[2:10]
factor=H(b'electricity');cid=H((310000).to_bytes(4,'big')+(65535).to_bytes(2,'big')+bytes.fromhex(factor[2:]))
targets={'1':{'t':1744947657,'version':200,'value_x1e4':vals[-1],'emission_x1e4':vals[-1]*100},'200':{'t':1744896514,'version':1,'value_x1e4':vals[0],'emission_x1e4':vals[0]*100}}
assert cid==json.loads((third/'prestate/public.json').read_text())['CID']
dump(out/'fixtures-draft.json',{'chain_id':2026111504,'region':310000,'industry':65535,'activity':100,'factor_type':factor,'cid':cid,'targets':targets,
 'transaction_selector':sel,'estimate_selector':estimate,'balance_wei':str(10**24),'participants':public,'cells':cells})
dump(out/'阶段01_协议输入.json',{'phase':'frozen workload/identities','status':'passed','total_formal_cells':75,'pilot_cells':15,'independent_transaction_round_signers':45,'independent_pilot_transaction_signers':9,
 'common_smart_contract_init_code_matches_batch3':dig,'solc':subprocess.check_output(['solc','--version']).decode().strip(),'standard_input_sha256':sha(art/'standard-input.json'),
 'historical_reference':{'selector_equivalent_Governor_Registry_Matcher':True,'fixture':'r1-L200-P1','source_actions_sha256':sha(third/'prestate/legal-local-actions.csv.gz'),'value_table_sha256':sha(build0/'values.json')},
 'business_conditions':'shared single original P1 L=200; identical eligibility, balance and nonce across fresh signers; different committed enterprise organization IDs; READ uses exact B0 caller and matcher at fixed block'})
print('compiled equal B0 & named B2; independent signers 54, cells',len(cells),'estimate selector',estimate)
