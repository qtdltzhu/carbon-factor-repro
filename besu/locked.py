from prepare import *
env()

from Crypto.Hash import keccak
z=B/'baselines';e=C/'对照'
if not (e/'accounts-public.json').exists():run(sys.executable,'-B',z/'identities.py')
if not (e/'build/compiler.json').exists():run(sys.executable,'-B',z/'compile.py')
actors=load(e/'accounts-public.json')['aliases']
roles={'A':1,'P':2,'Q':2,'R0':3,'R1':3,'R2':3,'U':4,'V':4,'X':0,'Z':0}
gov={k:{'role':v,'org':keccak.new(digest_bits=256,data=('org:'+k).encode()).hexdigest() if v>1 else '0'} for k,v in roles.items()}
save(e/'fixture-plan.json',dict(actors=actors,governors={'g':gov},defaultGovernor='g',slots={},values=dict(enumerate(load(C/'B0/build/values.json'),1))))
f=z/'common.go'
f.write_text(read(f).replace('0 /* @CUTOFF@ */',str(load(C/'B0/protocol.json')['E10_s191'])),encoding='utf8')
go(P/'locked.exe',z)
run(P/'locked.exe','prepare')
