from pathlib import Path
import json,sys
from Crypto.Hash import keccak
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.hazmat.primitives import serialization
def make(folder,target):
 folder.mkdir()
 nodes=[]
 for i in range(1,5):
  d=folder/f'node{i}';d.mkdir()
  k=ec.generate_private_key(ec.SECP256K1())
  (d/'key').write_text(f'{k.private_numbers().private_value:064x}',encoding='ascii')
  raw=k.public_key().public_bytes(serialization.Encoding.X962,serialization.PublicFormat.UncompressedPoint)[1:]
  nodes.append(dict(index=i,address='0x'+keccak.new(digest_bits=256,data=raw).digest()[-20:].hex(),node_public_key=raw.hex()))
 # QBFT RLP: 32 bytes of vanity, 4 address list, empty vote, zero round, empty seals.
 a=b''.join(bytes.fromhex('94'+x) for x in sorted(n['address'][2:] for n in nodes))
 body=b'\xa0'+bytes(32)+bytes([0xf8,len(a)])+a+bytes.fromhex('c080c0')
 target.write_text(json.dumps(dict(validators=nodes,extraData='0x'+(bytes([0xf8,len(body)])+body).hex())),encoding='utf8')
