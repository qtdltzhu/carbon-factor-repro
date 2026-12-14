"""Issue only NEW ephemeral research identities; public output contains no signing material."""
from pathlib import Path
import json,os,secrets
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.hazmat.primitives import serialization
from Crypto.Hash import keccak
base=Path(os.environ['TEMP'])/'codex-local-experiments'/'batch3v12-baselines-20261115'
out=Path('@RUNS@/第三批实验_E10-E11_20261115/对照')
base.mkdir(parents=True,exist_ok=True)
private={};public={}
for alias in 'A P Q R0 R1 R2 U V X Z'.split():
    key=ec.generate_private_key(ec.SECP256K1())
    raw=key.public_key().public_bytes(serialization.Encoding.X962,serialization.PublicFormat.UncompressedPoint)[1:]
    address='0x'+keccak.new(digest_bits=256,data=raw).hexdigest()[-40:]
    public[alias]=address;private[alias]=f'{key.private_numbers().private_value:064x}'
with (base/'new-signers.json').open('x',encoding='ascii') as f:json.dump(private,f)
with (out/'accounts-public.json').open('x',encoding='utf8') as f:json.dump({'chainId':2026111503,'aliases':public,'alloc':{v:{'balance':hex(10**24)} for v in public.values()}},f,indent=2)
print('Generated',len(public),'public addresses for synthetic baseline suite; signing material remains local.')
