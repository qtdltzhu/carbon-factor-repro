// SPDX-License-Identifier: MIT
pragma solidity ^0.8.19;

import "./AuthorityGovernorV2.sol";

/**
 * FactorRegistryV2
 *
 * V2.2.1 separates normal historical archive from security archive and keeps
 * version ordering and emergency confirmation explicit for the paper model.
 */
contract G1Safe {
    struct Deferred { uint32 prior; uint32 successor; uint64 cut; }
    mapping(bytes32=>Deferred) public deferred;
    mapping(bytes32=>bytes32) private lastClose;
    event CloseRequired(bytes32 indexed cid,uint32 prior,uint32 successor,uint64 cut);
    function _unlocked(bytes32 cid) internal view { require(deferred[cid].successor==0,"G1S:closure pending"); }

    uint8 public constant S_NIL = 0;
    uint8 public constant S_SUBMITTED = 2;
    uint8 public constant S_VERIFIED = 3;
    uint8 public constant S_APPROVED = 4;
    uint8 public constant S_REJECTED = 5;
    uint8 public constant S_ARCHIVED = 6;
    uint8 public constant S_PAUSED = 7;

    uint256 public constant MAX_CID_PAGE_SIZE = 200;

    uint8 public constant CID_NORMAL = 0;
    uint8 public constant CID_DISABLED = 1;
    uint8 public constant CID_ACTION_NONE = 0;
    uint8 public constant CID_ACTION_DISABLE = 1;
    uint8 public constant CID_ACTION_RECOVER = 2;

    struct Factor {
        uint64 validFrom;
        uint64 validTo;
        uint32 regionCode;
        uint16 industryCode;
        bytes32 factorType;
        uint8 state;
        bool securityArchived;
        uint32 prevVer;
        uint128 value;
        uint64 valueDelta;
        bytes32 methHash;
        address proposer;
        bytes32 ownerOrgIdHash;
        bytes32 voteRecHash;
        uint64 approvedAt;
    }

    struct VoteBox {
        uint64 deadline;
        uint32 nSnap;
        uint32 tauSnap;
        uint32 agreeVotes;
        uint32 rejectVotes;
        uint64 membershipEpoch;
        bytes32 voteAcc;
    }

    struct EmergencyPause {
        bytes32 initiatorOrgIdHash;
        uint64 deadline;
        uint8 previousState;
        bool active;
    }

    struct CIDPendingAction {
        bytes32 initiatorOrgIdHash;
        bytes32 evidenceHash;
        uint64 deadline;
        uint32 recoveryVersion;
        uint8 action;
        bool active;
    }

    AuthorityGovernorV2 public immutable gov;
    uint64 public immutable votingWindow;
    uint64 public immutable activationDelay;

    mapping(bytes32 => mapping(uint32 => Factor)) public factors;
    mapping(bytes32 => uint32) public latestVer;
    mapping(bytes32 => uint32) public latestEffectiveVer;
    mapping(bytes32 => uint32) public pendingVersion;
    mapping(bytes32 => mapping(uint32 => VoteBox)) public voteBox;
    mapping(bytes32 => mapping(uint32 => mapping(address => bool))) public voted;
    mapping(bytes32 => mapping(uint32 => mapping(bytes32 => bool))) public votedOrg;
    mapping(bytes32 => bool) public predefinedFactorTypes;
    mapping(bytes32 => bool) public supportedFactorTypes;
    mapping(bytes32 => uint8) public cidSecurityStatus;
    mapping(bytes32 => uint32) public recoveryFloorVersion;
    mapping(bytes32 => mapping(uint32 => uint64)) public pausedAt;
    mapping(bytes32 => mapping(uint32 => EmergencyPause)) public emergencyPause;
    mapping(bytes32 => CIDPendingAction) public pendingCIDAction;

    bytes32[] private allCids;
    mapping(bytes32 => bool) private cidExists;

    event FactorTypeConfigured(bytes32 indexed factorType, bool enabled, address indexed operator);
    event Proposed(
        bytes32 indexed cid,
        uint32 indexed version,
        bytes32 indexed factorType,
        uint32 regionCode,
        uint16 industryCode,
        address proposer,
        bytes32 ownerOrgIdHash,
        uint64 validFrom
    );
    event Verified(bytes32 indexed cid, uint32 indexed version, uint64 deadline, uint32 nSnap, uint32 tauSnap, uint64 membershipEpoch);
    event Voted(bytes32 indexed cid, uint32 indexed version, address indexed voter, bytes32 voterOrgIdHash, bool approve, uint32 agreeVotes, uint32 rejectVotes, uint32 tauSnap);
    event Approved(bytes32 indexed cid, uint32 indexed version, uint64 validFrom);
    event Rejected(bytes32 indexed cid, uint32 indexed version, string reason);
    event Archived(bytes32 indexed cid, uint32 indexed version, uint64 validTo, bytes32 reasonHash, address indexed regulator);
    event NormalVersionArchived(bytes32 indexed cid, uint32 indexed version, uint64 validTo);
    event SecurityVersionArchived(bytes32 indexed cid, uint32 indexed version, uint64 validTo, bytes32 reasonHash, address indexed regulator);
    event EmergencyPauseStarted(bytes32 indexed cid, uint32 indexed version, address indexed regulator, bytes32 initiatorOrgIdHash, uint64 deadline, bytes32 reasonHash);
    event EmergencyPauseResolved(bytes32 indexed cid, uint32 indexed version, address indexed regulator, bytes32 resolverOrgIdHash, bool archived, bytes32 reasonHash);
    event EmergencyPauseExpired(bytes32 indexed cid, uint32 indexed version);
    event CIDDisableProposed(bytes32 indexed cid, address indexed regulator, bytes32 indexed initiatorOrgIdHash, uint64 deadline, bytes32 reasonHash);
    event CIDDisableConfirmed(bytes32 indexed cid, address indexed regulator, bytes32 indexed resolverOrgIdHash, bytes32 reasonHash);
    event CIDDisableExpired(bytes32 indexed cid);
    event CIDRecoverProposed(bytes32 indexed cid, uint32 indexed recoveryVersion, address indexed regulator, bytes32 initiatorOrgIdHash, uint64 deadline, bytes32 repairEvidenceHash);
    event CIDRecoverConfirmed(bytes32 indexed cid, uint32 indexed recoveryVersion, address indexed regulator, bytes32 resolverOrgIdHash, bytes32 repairEvidenceHash);
    event CIDRecoverExpired(bytes32 indexed cid, uint32 indexed recoveryVersion);

    modifier onlyRole(uint8 role) {
        require(gov.roleOf(msg.sender) == role, "REG:forbidden");
        _;
    }

    modifier onlyAdmin() {
        require(gov.roleOf(msg.sender) == gov.ROLE_ADMIN(), "REG:not admin");
        _;
    }

    constructor(AuthorityGovernorV2 _gov, uint64 _votingWindow, uint64 _activationDelay) {
        require(address(_gov) != address(0), "REG:zero gov");
        require(_votingWindow > 0, "REG:zero window");
        require(_activationDelay > 0, "REG:zero activation delay");
        gov = _gov;
        votingWindow = _votingWindow;
        activationDelay = _activationDelay;
        _predefineFactorType(keccak256(abi.encodePacked("electricity")));
        _predefineFactorType(keccak256(abi.encodePacked("gas")));
        _predefineFactorType(keccak256(abi.encodePacked("diesel")));
        _predefineFactorType(keccak256(abi.encodePacked("steam")));
        _predefineFactorType(keccak256(abi.encodePacked("heat")));
    }

    function configureFactorType(bytes32 factorType, bool enabled) external onlyAdmin {
        require(factorType != bytes32(0), "REG:zero factor type");
        require(predefinedFactorTypes[factorType], "REG:unknown factor type");
        supportedFactorTypes[factorType] = enabled;
        emit FactorTypeConfigured(factorType, enabled, msg.sender);
    }

    function cidOf(uint32 regionCode, uint16 industryCode, bytes32 factorType) public pure returns (bytes32) {
        return keccak256(abi.encodePacked(regionCode, industryCode, factorType));
    }

    function cidCount() external view returns (uint256) {
        return allCids.length;
    }

    function cidAt(uint256 index) external view returns (bytes32) {
        require(index < allCids.length, "REG:cid index");
        return allCids[index];
    }

    function getCids(uint256 offset, uint256 limit) external view returns (bytes32[] memory cids) {
        require(limit <= MAX_CID_PAGE_SIZE, "REG:page too large");
        if (offset >= allCids.length || limit == 0) {
            return new bytes32[](0);
        }
        uint256 end = offset + limit;
        if (end > allCids.length) end = allCids.length;
        cids = new bytes32[](end - offset);
        for (uint256 i = offset; i < end; i++) {
            cids[i - offset] = allCids[i];
        }
    }

    function propose(
        uint32 regionCode,
        uint16 industryCode,
        bytes32 factorType,
        uint128 value,
        uint64 valueDelta,
        bytes32 methHash,
        uint64 validFrom,
        bytes32 ownerOrgIdHash
    ) external onlyRole(2) returns (bytes32 cid, uint32 ver) {
        require(regionCode != 0, "REG:bad region");
        require(industryCode != 0, "REG:bad industry");
        require(factorType != bytes32(0), "REG:zero factor type");
        require(supportedFactorTypes[factorType], "REG:unsupported factor type");
        require(validFrom > uint64(block.timestamp) + votingWindow, "REG:retroactive from");
        if (ownerOrgIdHash != bytes32(0)) {
            require(gov.orgOwnerOf(ownerOrgIdHash) != address(0), "REG:unknown owner org");
        }

        cid = cidOf(regionCode, industryCode, factorType);
        _unlocked(cid);
        require(pendingVersion[cid] == 0, "REG:pending version exists");
        uint32 predecessor = _latestGovernedVersion(cid);
        if (predecessor != 0) {
            require(validFrom > factors[cid][predecessor].validFrom, "REG:non-monotonic from");
        }

        if (!cidExists[cid]) {
            cidExists[cid] = true;
            allCids.push(cid);
        }
        ver = latestVer[cid] + 1;
        latestVer[cid] = ver;
        pendingVersion[cid] = ver;

        Factor storage f = factors[cid][ver];
        f.validFrom = validFrom;
        f.regionCode = regionCode;
        f.industryCode = industryCode;
        f.factorType = factorType;
        f.state = S_SUBMITTED;
        f.prevVer = ver - 1;
        f.value = value;
        f.valueDelta = valueDelta;
        f.methHash = methHash;
        f.proposer = msg.sender;
        f.ownerOrgIdHash = ownerOrgIdHash;

        emit Proposed(cid, ver, factorType, regionCode, industryCode, msg.sender, ownerOrgIdHash, validFrom);
    }

    function verify(bytes32 cid, uint32 ver) external onlyRole(2) {
        _unlocked(cid);
        Factor storage f = factors[cid][ver];
        require(f.state == S_SUBMITTED, "REG:not submitted");
        require(pendingVersion[cid] == ver, "REG:not pending version");
        require(msg.sender != f.proposer, "REG:self review forbidden");
        require(gov.bootstrapFinished(), "REG:bootstrap incomplete");

        (uint64 epoch, uint32 nSnap, uint32 tauSnap) = gov.regulatorSnapshot();
        require(nSnap >= gov.MIN_REGULATORS(), "REG:insufficient regulators");
        require(tauSnap > 0, "REG:no regulators");
        uint64 deadline = uint64(block.timestamp) + votingWindow;
        require(f.validFrom >= deadline + activationDelay, "REG:insufficient activation window");

        f.state = S_VERIFIED;
        VoteBox storage b = voteBox[cid][ver];
        b.deadline = deadline;
        b.nSnap = nSnap;
        b.tauSnap = tauSnap;
        b.membershipEpoch = epoch;
        emit Verified(cid, ver, deadline, nSnap, tauSnap, epoch);
    }

    function reject(bytes32 cid, uint32 ver, string calldata reason) external onlyRole(2) {
        _unlocked(cid);
        require(factors[cid][ver].state == S_SUBMITTED, "REG:not submitted");
        _reject(cid, ver, reason);
    }

    function vote(bytes32 cid, uint32 ver, bool approve) external {
        _unlocked(cid);
        Factor storage f = factors[cid][ver];
        require(f.state == S_VERIFIED, "REG:not verified");
        VoteBox storage b = voteBox[cid][ver];
        require(uint64(block.timestamp) <= b.deadline, "REG:voting closed, call expire");
        require(!gov.securityDisabled(msg.sender), "REG:security disabled");
        bytes32 voterOrgIdHash = gov.regulatorOrgIdAt(msg.sender, b.membershipEpoch);
        require(voterOrgIdHash != bytes32(0), "REG:not snapshot regulator");
        require(!votedOrg[cid][ver][voterOrgIdHash], "REG:duplicate org vote");

        voted[cid][ver][msg.sender] = true;
        votedOrg[cid][ver][voterOrgIdHash] = true;
        if (approve) {
            b.agreeVotes += 1;
        } else {
            b.rejectVotes += 1;
        }
        b.voteAcc = keccak256(abi.encodePacked(b.voteAcc, voterOrgIdHash, msg.sender, approve));
        emit Voted(cid, ver, msg.sender, voterOrgIdHash, approve, b.agreeVotes, b.rejectVotes, b.tauSnap);

        if (b.agreeVotes >= b.tauSnap) {
            _approve(cid, ver, b.voteAcc);
        } else if (b.rejectVotes > b.nSnap - b.tauSnap) {
            _reject(cid, ver, "approval threshold unreachable");
        }
    }

    function expire(bytes32 cid, uint32 ver) external {
        _unlocked(cid);
        require(factors[cid][ver].state == S_VERIFIED, "REG:not verified");
        require(uint64(block.timestamp) > voteBox[cid][ver].deadline, "REG:not expired");
        _reject(cid, ver, "voting window expired");
    }

    function startEmergencyPause(bytes32 cid, uint32 ver, bytes32 reasonHash) external onlyRole(3) {
        _unlocked(cid);
        require(reasonHash != bytes32(0), "REG:zero reason");
        Factor storage f = factors[cid][ver];
        EmergencyPause storage pause = emergencyPause[cid][ver];
        require(!pause.active, "REG:pause active");

        uint8 previousState = f.state;
        require(
            previousState == S_APPROVED ||
                (previousState == S_ARCHIVED && !f.securityArchived),
            "REG:not pausable"
        );
        (uint32 currentVersion,) = _findMatch(cid, uint64(block.timestamp), msg.sender);
        require(currentVersion == ver, "REG:not currently effective");

        bytes32 initiatorOrgIdHash = _currentRegulatorOrg();
        pause.initiatorOrgIdHash = initiatorOrgIdHash;
        pause.deadline = uint64(block.timestamp) + votingWindow;
        pause.previousState = previousState;
        pause.active = true;

        f.state = S_PAUSED;
        pausedAt[cid][ver] = uint64(block.timestamp);
        emit EmergencyPauseStarted(cid, ver, msg.sender, initiatorOrgIdHash, pause.deadline, reasonHash);
        _refreshLatestEffectiveVer(cid);
    }

    function resolveEmergencyPause(bytes32 cid, uint32 ver, bool archiveIt, bytes32 reasonHash) external onlyRole(3) {
        _unlocked(cid);
        require(reasonHash != bytes32(0), "REG:zero reason");
        Factor storage f = factors[cid][ver];
        EmergencyPause storage pause = emergencyPause[cid][ver];
        require(f.state == S_PAUSED && pause.active, "REG:not paused");
        require(uint64(block.timestamp) <= pause.deadline, "REG:pause expired");
        bytes32 resolverOrgIdHash = _currentRegulatorOrg();
        require(resolverOrgIdHash != pause.initiatorOrgIdHash, "REG:same regulator org");
        pause.active = false;

        if (archiveIt) {
            _finalizeSecurityArchive(cid, ver, reasonHash, msg.sender);
        } else {
            require(
                pause.previousState == S_APPROVED || pause.previousState == S_ARCHIVED,
                "REG:bad previous state"
            );
            f.state = pause.previousState;
            pausedAt[cid][ver] = 0;
            emit EmergencyPauseResolved(cid, ver, msg.sender, resolverOrgIdHash, false, reasonHash);
            _refreshLatestEffectiveVer(cid);
        }
    }

    function expireEmergencyPause(bytes32 cid, uint32 ver) external {
        _unlocked(cid);
        Factor storage f = factors[cid][ver];
        EmergencyPause storage pause = emergencyPause[cid][ver];
        require(f.state == S_PAUSED && pause.active, "REG:not paused");
        require(uint64(block.timestamp) > pause.deadline, "REG:not expired");
        require(
            pause.previousState == S_APPROVED || pause.previousState == S_ARCHIVED,
            "REG:bad previous state"
        );
        pause.active = false;
        f.state = pause.previousState;
        pausedAt[cid][ver] = 0;
        emit EmergencyPauseExpired(cid, ver);
        _refreshLatestEffectiveVer(cid);
    }

    function proposeCIDDisable(bytes32 cid, bytes32 reasonHash) external onlyRole(3) {
        _unlocked(cid);
        require(reasonHash != bytes32(0), "REG:zero reason");
        require(latestVer[cid] > 0, "REG:unknown cid");
        require(cidSecurityStatus[cid] == CID_NORMAL, "REG:cid not normal");
        CIDPendingAction storage action = pendingCIDAction[cid];
        require(!action.active, "REG:cid action active");
        bytes32 initiatorOrgIdHash = _currentRegulatorOrg();
        action.initiatorOrgIdHash = initiatorOrgIdHash;
        action.evidenceHash = reasonHash;
        action.deadline = uint64(block.timestamp) + votingWindow;
        action.recoveryVersion = 0;
        action.action = CID_ACTION_DISABLE;
        action.active = true;
        emit CIDDisableProposed(cid, msg.sender, initiatorOrgIdHash, action.deadline, reasonHash);
    }

    function confirmCIDDisable(bytes32 cid) external onlyRole(3) {
        _unlocked(cid);
        CIDPendingAction storage action = pendingCIDAction[cid];
        require(action.active && action.action == CID_ACTION_DISABLE, "REG:no disable action");
        require(uint64(block.timestamp) <= action.deadline, "REG:cid action expired");
        require(cidSecurityStatus[cid] == CID_NORMAL, "REG:cid not normal");
        bytes32 resolverOrgIdHash = _currentRegulatorOrg();
        require(resolverOrgIdHash != action.initiatorOrgIdHash, "REG:same regulator org");
        bytes32 reasonHash = action.evidenceHash;
        action.active = false;
        cidSecurityStatus[cid] = CID_DISABLED;
        emit CIDDisableConfirmed(cid, msg.sender, resolverOrgIdHash, reasonHash);
        _refreshLatestEffectiveVer(cid);
    }

    function proposeCIDRecover(bytes32 cid, uint32 recoveryVersion, bytes32 repairEvidenceHash) external onlyRole(3) {
        _unlocked(cid);
        require(repairEvidenceHash != bytes32(0), "REG:zero evidence");
        require(cidSecurityStatus[cid] == CID_DISABLED, "REG:cid not disabled");
        require(recoveryVersion >= recoveryFloorVersion[cid], "REG:recovery floor decrease");
        require(factors[cid][recoveryVersion].state == S_APPROVED, "REG:bad recovery version");
        CIDPendingAction storage action = pendingCIDAction[cid];
        require(!action.active, "REG:cid action active");
        bytes32 initiatorOrgIdHash = _currentRegulatorOrg();
        action.initiatorOrgIdHash = initiatorOrgIdHash;
        action.evidenceHash = repairEvidenceHash;
        action.deadline = uint64(block.timestamp) + votingWindow;
        action.recoveryVersion = recoveryVersion;
        action.action = CID_ACTION_RECOVER;
        action.active = true;
        emit CIDRecoverProposed(cid, recoveryVersion, msg.sender, initiatorOrgIdHash, action.deadline, repairEvidenceHash);
    }

    function confirmCIDRecover(bytes32 cid) external onlyRole(3) {
        _unlocked(cid);
        CIDPendingAction storage action = pendingCIDAction[cid];
        require(action.active && action.action == CID_ACTION_RECOVER, "REG:no recover action");
        require(uint64(block.timestamp) <= action.deadline, "REG:cid action expired");
        require(cidSecurityStatus[cid] == CID_DISABLED, "REG:cid not disabled");
        require(action.recoveryVersion >= recoveryFloorVersion[cid], "REG:recovery floor decrease");
        require(factors[cid][action.recoveryVersion].state == S_APPROVED, "REG:bad recovery version");
        bytes32 resolverOrgIdHash = _currentRegulatorOrg();
        require(resolverOrgIdHash != action.initiatorOrgIdHash, "REG:same regulator org");

        uint32 recoveryVersion = action.recoveryVersion;
        bytes32 evidenceHash = action.evidenceHash;
        action.active = false;
        cidSecurityStatus[cid] = CID_NORMAL;
        recoveryFloorVersion[cid] = recoveryVersion;
        emit CIDRecoverConfirmed(cid, recoveryVersion, msg.sender, resolverOrgIdHash, evidenceHash);
        _refreshLatestEffectiveVer(cid);
    }

    function expireCIDAction(bytes32 cid) external {
        _unlocked(cid);
        CIDPendingAction storage action = pendingCIDAction[cid];
        require(action.active, "REG:no cid action");
        require(uint64(block.timestamp) > action.deadline, "REG:not expired");
        uint8 actionType = action.action;
        uint32 recoveryVersion = action.recoveryVersion;
        action.active = false;
        if (actionType == CID_ACTION_DISABLE) {
            emit CIDDisableExpired(cid);
        } else {
            emit CIDRecoverExpired(cid, recoveryVersion);
        }
    }

    function refreshLatestEffectiveVer(bytes32 cid) external returns (uint32) {
        return _refreshLatestEffectiveVer(cid);
    }

    function currentEffectiveVersion(bytes32 cid, uint64 activityTs, address caller) external view returns (uint32 matchedVersion, uint128 factorValue) {
        return _findMatch(cid, activityTs, caller);
    }

    function visible(bytes32 cid, uint32 ver, address caller) public view returns (bool) {
        Factor storage f = factors[cid][ver];
        if (f.ownerOrgIdHash == bytes32(0)) return true;
        if (gov.orgIdHashOf(caller) == f.ownerOrgIdHash) return true;
        uint8 role = gov.roleOf(caller);
        return role == gov.ROLE_ADMIN() || role == gov.ROLE_REGULATOR();
    }

    function findMatch(bytes32 cid, uint64 activityTs, address caller) external view returns (uint32 matchedVersion, uint128 factorValue) {
        return _findMatch(cid, activityTs, caller);
    }

    function _findMatch(bytes32 cid, uint64 activityTs, address caller) internal view returns (uint32 matchedVersion, uint128 factorValue) {
        if (deferred[cid].successor!=0 || cidSecurityStatus[cid] == CID_DISABLED) return (0, 0);
        uint32 v = latestVer[cid];
        while (v > 0) {
            Factor storage f = factors[cid][v];
            if (activityTs >= f.validFrom && (f.validTo == 0 || activityTs < f.validTo)) {
                if (f.state == S_PAUSED || (f.state == S_ARCHIVED && f.securityArchived)) {
                    return (0, 0);
                }
                if (f.state == S_APPROVED || (f.state == S_ARCHIVED && !f.securityArchived)) {
                    if (v < recoveryFloorVersion[cid] || !visible(cid, v, caller)) return (0, 0);
                    return (v, f.value);
                }
            }
            v = f.prevVer;
        }
        return (0, 0);
    }

    function _approve(bytes32 cid, uint32 ver, bytes32 voteAcc) internal {
        Factor storage f = factors[cid][ver];
        require(f.state == S_VERIFIED, "REG:not verified");
        require(pendingVersion[cid] == ver, "REG:not pending version");
        require(f.validFrom >= uint64(block.timestamp) + activationDelay, "REG:activation delay");

        for (uint32 higher = latestVer[cid]; higher > ver; higher--) {
            require(!_isGovernedState(factors[cid][higher].state), "REG:higher version finalized");
        }

        uint32 openPredecessor = 0;
        for (uint32 previous = ver - 1; previous > 0; previous--) {
            Factor storage p = factors[cid][previous];
            if (_isGovernedState(p.state) && p.validTo == 0) {
                require(openPredecessor == 0, "REG:multiple open predecessors");
                openPredecessor = previous;
            }
        }
        if(openPredecessor!=0) {
            Factor storage predecessor=factors[cid][openPredecessor];
            require(predecessor.state==S_APPROVED && !predecessor.securityArchived && f.validFrom>predecessor.validFrom,"G1S:previous");
            deferred[cid]=Deferred(openPredecessor,ver,f.validFrom);
            f.approvedAt=uint64(block.timestamp);
            f.voteRecHash=voteAcc;
            latestEffectiveVer[cid]=0;
            emit CloseRequired(cid,openPredecessor,ver,f.validFrom);
            return;
        }
        f.state = S_APPROVED;
        f.approvedAt = uint64(block.timestamp);
        f.voteRecHash = voteAcc;
        pendingVersion[cid] = 0;
        emit Approved(cid, ver, f.validFrom);
        _refreshLatestEffectiveVer(cid);
    }

    function finishClose(bytes32 cid,uint32 prior,uint32 successor,uint64 cut) external onlyRole(3) {
        require(!gov.securityDisabled(msg.sender) && gov.orgIdHashOf(msg.sender)!=bytes32(0),"G1S:regulator");
        bytes32 key=keccak256(abi.encode(cid,prior,successor,cut));
        Deferred memory op=deferred[cid];
        if(op.successor==0){require(key==lastClose[cid],"G1S:no matching close");return;}
        require(prior!=0 && prior==op.prior && successor==op.successor && cut==op.cut,"G1S:binding");
        Factor storage f=factors[cid][successor];
        Factor storage p=factors[cid][prior];
        require(p.state==S_APPROVED && !p.securityArchived && p.validTo==0 && p.validFrom<cut &&
                f.state==S_VERIFIED && f.validFrom==cut && pendingVersion[cid]==successor &&
                f.approvedAt!=0 && voteBox[cid][successor].agreeVotes>=voteBox[cid][successor].tauSnap,"G1S:threshold");
        p.validTo=cut;p.state=S_ARCHIVED;p.securityArchived=false;
        emit Archived(cid,prior,cut,bytes32(0),address(0));emit NormalVersionArchived(cid,prior,cut);
        f.state=S_APPROVED;pendingVersion[cid]=0;lastClose[cid]=key;delete deferred[cid];
        emit Approved(cid,successor,cut);_refreshLatestEffectiveVer(cid);
    }

    function _reject(bytes32 cid, uint32 ver, string memory reason) internal {
        Factor storage f = factors[cid][ver];
        require(f.state == S_SUBMITTED || f.state == S_VERIFIED, "REG:not rejectable");
        f.state = S_REJECTED;
        if (pendingVersion[cid] == ver) pendingVersion[cid] = 0;
        emit Rejected(cid, ver, reason);
    }

    function _latestGovernedVersion(bytes32 cid) internal view returns (uint32) {
        uint32 v = latestVer[cid];
        while (v > 0) {
            if (_isGovernedState(factors[cid][v].state)) return v;
            v = factors[cid][v].prevVer;
        }
        return 0;
    }

    function _refreshLatestEffectiveVer(bytes32 cid) internal returns (uint32) {
        if (deferred[cid].successor!=0 || cidSecurityStatus[cid] == CID_DISABLED) {
            latestEffectiveVer[cid] = 0;
            return 0;
        }
        uint64 nowTs = uint64(block.timestamp);
        uint32 v = latestVer[cid];
        while (v > 0) {
            Factor storage f = factors[cid][v];
            if (nowTs >= f.validFrom && (f.validTo == 0 || nowTs < f.validTo)) {
                if (f.state == S_PAUSED || (f.state == S_ARCHIVED && f.securityArchived)) break;
                if (
                    v >= recoveryFloorVersion[cid] &&
                    (f.state == S_APPROVED || (f.state == S_ARCHIVED && !f.securityArchived))
                ) {
                    latestEffectiveVer[cid] = v;
                    return v;
                }
            }
            v = f.prevVer;
        }
        latestEffectiveVer[cid] = 0;
        return 0;
    }

    function _finalizeSecurityArchive(bytes32 cid, uint32 ver, bytes32 reasonHash, address regulator) internal {
        Factor storage f = factors[cid][ver];
        require(f.state == S_PAUSED, "REG:not paused");
        uint64 startedAt = pausedAt[cid][ver];
        require(startedAt >= f.validFrom, "REG:bad pause time");
        f.validTo = startedAt;
        f.state = S_ARCHIVED;
        f.securityArchived = true;
        bytes32 resolverOrgIdHash = gov.orgIdHashOf(regulator);
        emit Archived(cid, ver, f.validTo, reasonHash, regulator);
        emit SecurityVersionArchived(cid, ver, f.validTo, reasonHash, regulator);
        emit EmergencyPauseResolved(cid, ver, regulator, resolverOrgIdHash, true, reasonHash);
        _refreshLatestEffectiveVer(cid);
    }

    function _currentRegulatorOrg() internal view returns (bytes32 orgIdHash) {
        orgIdHash = gov.orgIdHashOf(msg.sender);
        require(orgIdHash != bytes32(0), "REG:no regulator org");
    }

    function _isGovernedState(uint8 state) internal pure returns (bool) {
        return state == S_APPROVED || state == S_ARCHIVED || state == S_PAUSED;
    }

    function _predefineFactorType(bytes32 factorType) internal {
        predefinedFactorTypes[factorType] = true;
    }
}
