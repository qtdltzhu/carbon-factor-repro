from pathlib import Path
import json,hashlib,subprocess,csv,time
D=Path(__file__).resolve().parent;ROOT=D.parents[3]; OUT=Path("@RUNS@/第三批实验_E10-E11_20261115/B0");ART=OUT/"build";ART.mkdir(exist_ok=True,parents=True)
files=["AuthorityGovernorV2","FactorRegistryV2","CarbonMatcherV2"]
inputs={"language":"Solidity","sources":{n+".sol":{"content":(ROOT/"contracts/solidity"/(n+".sol")).read_text(encoding="utf8")} for n in files},"settings":{"viaIR":True,"optimizer":{"enabled":True,"runs":200},"evmVersion":"shanghai","outputSelection":{"*":{"*":["abi","evm.bytecode.object","evm.deployedBytecode.object","evm.deployedBytecode.sourceMap","evm.deployedBytecode.immutableReferences","storageLayout"],"":["ast"]}}}}
inputs["sources"]["B0CountView.sol"]={"content":(D/"B0CountView.sol").read_text(encoding="utf8")};files.append("B0CountView")
p=subprocess.run(["solc","--standard-json"],input=json.dumps(inputs).encode(),stdout=subprocess.PIPE,stderr=subprocess.PIPE);p.check_returncode();res=json.loads(p.stdout);assert not any(e["severity"]=="error" for e in res.get("errors",[])),res.get("errors")
(ART/"standard-input.json").write_text(json.dumps(inputs,indent=2)+"\n",encoding="utf8")
for n in files:
 a=res["contracts"][n+".sol"][n];(ART/(n+".abi")).write_text(json.dumps(a["abi"]),encoding="utf8");(ART/(n+".bin")).write_text(a["evm"]["bytecode"]["object"],encoding="ascii");(ART/(n+".runtime.json")).write_text(json.dumps(a["evm"]["deployedBytecode"]),encoding="utf8")
(ART/"compiler-result.json").write_text(json.dumps(res),encoding="utf8")
settings={"votingWindow":100,"activationDelay":10,"region":310000,"industry":65535,"activity":100,"factorType":"keccak256(electricity)","method":"keccak256(batch3-v12-method)","merit_delta":55,"public_owner":"0x"+"00"*32,"s_relative_base":0x68010101,"s_step":257,"chainID":2026111503,"gas_budget":30000000,"regulators":3,"threshold":3,"history_governance":"propose=s_j-150, verify=s_j-145, votes=s_j-140/-135/-130; review reject=s_j-145","created":time.time(),"E10_s191":(int(time.time())//3600+6)*3600,"E10_sstep":257,"E11":"five equivalent contract instances per length/trajectory; Ls=4/8/16/32/64/128/200; P1 & P3 sh=latest s_L; P1/P3A deep=s1; P3B deep=s_(L-1); ten distinct deterministic all-nonzero 32-byte IDs","E10_d1":"uses actual E11 L200 P1-shallow IDs/transactions; same binary, target public CID and version/value + activity type, independent eligible equivalent matcher fixture, not the same E10 address/cutoff"}
if not (OUT/"protocol.json").exists():(OUT/"protocol.json").write_text(json.dumps(settings,indent=2)+"\n",encoding="utf8")
