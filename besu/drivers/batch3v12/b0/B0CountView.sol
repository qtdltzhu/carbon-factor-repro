// SPDX-License-Identifier: MIT
pragma solidity ^0.8.19;
import "./FactorRegistryV2.sol";
// Non-charging external counter: reads the original registry getter instead of mutating or replacing it.
contract B0CountView {
 struct Item {uint64 start;uint64 end;uint32 region;uint16 industry;bytes32 ftype;uint8 st;bool security;uint32 prev;uint128 value;uint64 delta;bytes32 meth;address proposer;bytes32 owner;bytes32 vote;uint64 approved;}
 function counted(FactorRegistryV2 r, bytes32 cid,uint64 t,address caller) external view returns(uint256 visits,uint256 notCovered,uint256 rejectedCovered,uint32 found,uint128 value){
    if(r.cidSecurityStatus(cid)==r.CID_DISABLED())return(0,0,0,0,0);
    uint32 v=r.latestVer(cid);while(v!=0){++visits;
      (bool ok,bytes memory out)=address(r).staticcall(abi.encodeWithSelector(r.factors.selector,cid,v));require(ok);Item memory f=abi.decode(out,(Item));
      if(t<f.start||(f.end!=0&&t>=f.end)){++notCovered;}
      else if(f.st==r.S_PAUSED()||(f.st==r.S_ARCHIVED()&&f.security)){return(visits,notCovered,rejectedCovered,0,0);}
      else if(f.st==r.S_APPROVED()||f.st==r.S_ARCHIVED()){if(v<r.recoveryFloorVersion(cid)||!r.visible(cid,v,caller))return(visits,notCovered,rejectedCovered,0,0);return(visits,notCovered,rejectedCovered,v,f.value);}
      else if(f.st==r.S_REJECTED()){++rejectedCovered;} v=f.prev;
    }
 }
}

