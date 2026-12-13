// SPDX-License-Identifier: MIT
pragma solidity ^0.8.19;

/**
 * AuthorityGovernorV2
 *
 * V2.2 keeps membership governance bounded and auditable:
 * - Admin bootstraps at least three regulators, then finalizes bootstrap.
 * - Regulator changes after bootstrap use snapshot voting with a deadline.
 * - Historical regulator organization identity is preserved per epoch.
 */
contract AuthorityGovernorV2 {
    uint8 public constant ROLE_NONE = 0;
    uint8 public constant ROLE_ADMIN = 1;
    uint8 public constant ROLE_EXPERT = 2;
    uint8 public constant ROLE_REGULATOR = 3;
    uint8 public constant ROLE_ENTERPRISE = 4;

    uint32 public constant MIN_REGULATORS = 3;
    uint32 public constant MAX_REGULATORS = 64;
    uint64 public constant MEMBER_VOTING_WINDOW = 1 days;

    uint8 public constant MP_NONE = 0;
    uint8 public constant MP_ACTIVE = 1;
    uint8 public constant MP_FINALIZED = 2;
    uint8 public constant MP_REJECTED = 3;
    uint8 public constant MP_EXPIRED = 4;

    enum MemberAction {
        ADD_REGULATOR,
        REMOVE_REGULATOR,
        REPLACE_REGULATOR,
        SECURITY_DISABLE_REGULATOR
    }

    struct RegulatorMembership {
        uint64 joinedEpoch;
        uint64 leftEpoch;
        bytes32 orgIdHash;
    }

    struct MemberProposal {
        MemberAction action;
        address target;
        address replacement;
        bytes32 orgIdHash;
        bytes32 evidenceHash;
        bytes32 targetOrgIdHash;
        uint64 membershipEpoch;
        uint64 targetMembershipEpoch;
        uint64 deadline;
        uint32 nSnap;
        uint32 tauSnap;
        uint32 agreeVotes;
        uint32 rejectVotes;
        uint8 targetRole;
        uint8 status;
        bytes32 voteAcc;
    }

    mapping(address => uint8) public roleOf;
    mapping(address => bytes32) public orgIdHashOf;
    mapping(address => bytes32) public lastOrgIdHashOf;
    mapping(bytes32 => address) public orgOwnerOf;
    mapping(address => RegulatorMembership) public regulatorMembershipOf;
    mapping(address => bool) public securityDisabled;

    mapping(address => RegulatorMembership[]) private regulatorMembershipHistory;
    mapping(uint256 => MemberProposal) public memberProposals;
    mapping(uint256 => mapping(bytes32 => bool)) public memberProposalVotedOrg;

    bool public bootstrapFinished;
    uint32 public regulatorCount;
    uint64 public currentMembershipEpoch;
    uint256 public nextMemberProposalId = 1;

    event BootstrapFinalized(address indexed admin);
    event MemberAdded(address indexed member, uint8 indexed role, bytes32 indexed orgIdHash, uint64 membershipEpoch);
    event MemberRevoked(address indexed member, uint8 indexed previousRole, bytes32 indexed orgIdHash, bytes32 evidenceHash, uint64 membershipEpoch);
    event MemberAddressChanged(address indexed oldMember, address indexed newMember, uint8 indexed role, bytes32 orgIdHash, uint64 membershipEpoch);
    event MemberSecurityDisabled(address indexed member, uint8 indexed previousRole, bytes32 indexed orgIdHash, bytes32 evidenceHash, uint64 membershipEpoch);
    event RegulatorSecurityDisabled(address indexed regulator, bytes32 indexed orgIdHash, bytes32 indexed evidenceHash, uint64 membershipEpoch);
    event OrgBound(address indexed member, bytes32 indexed orgIdHash);
    event MemberProposalCreated(
        uint256 indexed proposalId,
        MemberAction action,
        address indexed target,
        address replacement,
        bytes32 orgIdHash,
        uint64 deadline,
        uint32 nSnap,
        uint32 tauSnap
    );
    event MemberProposalVoted(
        uint256 indexed proposalId,
        address indexed voter,
        bytes32 indexed voterOrgIdHash,
        bool approve,
        uint32 agreeVotes,
        uint32 rejectVotes,
        uint32 tauSnap
    );
    event MemberProposalFinalized(uint256 indexed proposalId, bool executed);
    event MemberProposalRejected(uint256 indexed proposalId);
    event MemberProposalExpired(uint256 indexed proposalId);

    modifier onlyAdmin() {
        require(roleOf[msg.sender] == ROLE_ADMIN, "AUTH:not admin");
        _;
    }

    modifier onlyRegulator() {
        require(roleOf[msg.sender] == ROLE_REGULATOR, "AUTH:not regulator");
        require(!securityDisabled[msg.sender], "AUTH:disabled");
        _;
    }

    constructor() {
        roleOf[msg.sender] = ROLE_ADMIN;
        currentMembershipEpoch = 1;
    }

    function finalizeBootstrap() external onlyAdmin {
        require(!bootstrapFinished, "AUTH:bootstrap done");
        require(regulatorCount >= MIN_REGULATORS, "AUTH:too few regulators");
        bootstrapFinished = true;
        emit BootstrapFinalized(msg.sender);
    }

    function addMember(address member, uint8 role, bytes32 orgIdHash) external onlyAdmin {
        if (bootstrapFinished) {
            require(role != ROLE_REGULATOR, "AUTH:regulator via proposal");
        }
        _addMember(member, role, orgIdHash);
    }

    function revokeMember(address member, bytes32 evidenceHash) external onlyAdmin {
        if (bootstrapFinished) {
            require(roleOf[member] != ROLE_REGULATOR, "AUTH:regulator via proposal");
        }
        _revokeMember(member, evidenceHash);
    }

    function replaceMemberAddress(address oldMember, address newMember) external onlyAdmin {
        if (bootstrapFinished) {
            require(roleOf[oldMember] != ROLE_REGULATOR, "AUTH:regulator via proposal");
        }
        _replaceMemberAddress(oldMember, newMember);
    }

    function securityDisableMember(address member, bytes32 evidenceHash) external onlyAdmin {
        if (bootstrapFinished) {
            require(roleOf[member] != ROLE_REGULATOR, "AUTH:regulator via proposal");
        }
        _securityDisableMember(member, evidenceHash);
    }

    function proposeAddRegulator(address member, bytes32 orgIdHash) external onlyRegulator returns (uint256 proposalId) {
        require(bootstrapFinished, "AUTH:bootstrap");
        require(member != address(0), "AUTH:zero member");
        require(orgIdHash != bytes32(0), "AUTH:zero org");
        proposalId = _createMemberProposal(MemberAction.ADD_REGULATOR, member, address(0), orgIdHash, bytes32(0));
    }

    function proposeRemoveRegulator(address member, bytes32 evidenceHash) external onlyRegulator returns (uint256 proposalId) {
        require(bootstrapFinished, "AUTH:bootstrap");
        require(roleOf[member] == ROLE_REGULATOR, "AUTH:not regulator");
        require(evidenceHash != bytes32(0), "AUTH:zero evidence");
        proposalId = _createMemberProposal(MemberAction.REMOVE_REGULATOR, member, address(0), bytes32(0), evidenceHash);
    }

    function proposeReplaceRegulator(address oldMember, address newMember) external onlyRegulator returns (uint256 proposalId) {
        require(bootstrapFinished, "AUTH:bootstrap");
        require(roleOf[oldMember] == ROLE_REGULATOR, "AUTH:not regulator");
        require(newMember != address(0), "AUTH:zero member");
        proposalId = _createMemberProposal(MemberAction.REPLACE_REGULATOR, oldMember, newMember, bytes32(0), bytes32(0));
    }

    function proposeSecurityDisableRegulator(address member, bytes32 evidenceHash) external onlyRegulator returns (uint256 proposalId) {
        require(bootstrapFinished, "AUTH:bootstrap");
        require(roleOf[member] == ROLE_REGULATOR, "AUTH:not regulator");
        require(evidenceHash != bytes32(0), "AUTH:zero evidence");
        proposalId = _createMemberProposal(MemberAction.SECURITY_DISABLE_REGULATOR, member, address(0), bytes32(0), evidenceHash);
    }

    function voteMemberProposal(uint256 proposalId, bool approve) external {
        MemberProposal storage p = memberProposals[proposalId];
        require(p.status == MP_ACTIVE, "AUTH:not active");
        require(uint64(block.timestamp) <= p.deadline, "AUTH:voting closed");
        require(!securityDisabled[msg.sender], "AUTH:disabled");

        bytes32 voterOrgIdHash = regulatorOrgIdAt(msg.sender, p.membershipEpoch);
        require(voterOrgIdHash != bytes32(0), "AUTH:not snapshot regulator");
        require(!memberProposalVotedOrg[proposalId][voterOrgIdHash], "AUTH:duplicate org vote");

        memberProposalVotedOrg[proposalId][voterOrgIdHash] = true;
        if (approve) {
            p.agreeVotes += 1;
        } else {
            p.rejectVotes += 1;
        }
        p.voteAcc = keccak256(abi.encodePacked(p.voteAcc, voterOrgIdHash, msg.sender, approve));
        emit MemberProposalVoted(proposalId, msg.sender, voterOrgIdHash, approve, p.agreeVotes, p.rejectVotes, p.tauSnap);

        if (p.rejectVotes > p.nSnap - p.tauSnap) {
            p.status = MP_REJECTED;
            emit MemberProposalRejected(proposalId);
        }
    }

    function finalizeMemberProposal(uint256 proposalId) external {
        MemberProposal storage p = memberProposals[proposalId];
        require(p.status == MP_ACTIVE, "AUTH:not active");
        require(uint64(block.timestamp) <= p.deadline, "AUTH:voting closed");
        require(p.agreeVotes >= p.tauSnap, "AUTH:not enough votes");
        _validateProposalTarget(p);

        if (p.action == MemberAction.REMOVE_REGULATOR || p.action == MemberAction.SECURITY_DISABLE_REGULATOR) {
            require(regulatorCount > MIN_REGULATORS, "AUTH:min regulators");
        }

        p.status = MP_FINALIZED;
        if (p.action == MemberAction.ADD_REGULATOR) {
            _addMember(p.target, ROLE_REGULATOR, p.orgIdHash);
        } else if (p.action == MemberAction.REMOVE_REGULATOR) {
            _revokeMember(p.target, p.evidenceHash);
        } else if (p.action == MemberAction.REPLACE_REGULATOR) {
            _replaceMemberAddress(p.target, p.replacement);
        } else if (p.action == MemberAction.SECURITY_DISABLE_REGULATOR) {
            _securityDisableMember(p.target, p.evidenceHash);
        }
        emit MemberProposalFinalized(proposalId, true);
    }

    function expireMemberProposal(uint256 proposalId) external {
        MemberProposal storage p = memberProposals[proposalId];
        require(p.status == MP_ACTIVE, "AUTH:not active");
        require(uint64(block.timestamp) > p.deadline, "AUTH:not expired");
        p.status = MP_EXPIRED;
        emit MemberProposalExpired(proposalId);
    }

    function regulatorSnapshot() external view returns (uint64 epoch, uint32 nSnap, uint32 tauSnap) {
        return _regulatorSnapshot();
    }

    function isRegulatorAt(address member, uint64 epoch) public view returns (bool) {
        return regulatorOrgIdAt(member, epoch) != bytes32(0);
    }

    function regulatorOrgIdAt(address member, uint64 epoch) public view returns (bytes32) {
        RegulatorMembership[] storage history = regulatorMembershipHistory[member];
        for (uint256 i = history.length; i > 0; i--) {
            RegulatorMembership storage membership = history[i - 1];
            if (
                membership.joinedEpoch <= epoch &&
                (membership.leftEpoch == 0 || epoch < membership.leftEpoch)
            ) {
                return membership.orgIdHash;
            }
        }
        return bytes32(0);
    }

    function votingOrgIdHashOf(address member) public view returns (bytes32) {
        bytes32 orgIdHash = orgIdHashOf[member];
        if (orgIdHash != bytes32(0)) {
            return orgIdHash;
        }
        return lastOrgIdHashOf[member];
    }

    function tau() public view returns (uint32) {
        return tauFor(regulatorCount);
    }

    function tauFor(uint32 n) public pure returns (uint32) {
        return n == 0 ? 0 : (2 * n) / 3 + 1;
    }

    function _createMemberProposal(
        MemberAction action,
        address target,
        address replacement,
        bytes32 orgIdHash,
        bytes32 evidenceHash
    ) internal returns (uint256 proposalId) {
        (uint64 epoch, uint32 nSnap, uint32 tauSnap) = _regulatorSnapshot();
        require(nSnap >= MIN_REGULATORS && nSnap <= MAX_REGULATORS, "AUTH:bad regulator count");

        proposalId = nextMemberProposalId++;
        MemberProposal storage p = memberProposals[proposalId];
        p.action = action;
        p.target = target;
        p.replacement = replacement;
        p.orgIdHash = orgIdHash;
        p.evidenceHash = evidenceHash;
        p.targetOrgIdHash = orgIdHashOf[target];
        p.membershipEpoch = epoch;
        p.targetMembershipEpoch = regulatorMembershipOf[target].joinedEpoch;
        p.deadline = uint64(block.timestamp) + MEMBER_VOTING_WINDOW;
        p.nSnap = nSnap;
        p.tauSnap = tauSnap;
        p.targetRole = roleOf[target];
        p.status = MP_ACTIVE;

        emit MemberProposalCreated(proposalId, action, target, replacement, orgIdHash, p.deadline, nSnap, tauSnap);
        bytes32 voterOrgIdHash = regulatorOrgIdAt(msg.sender, epoch);
        require(voterOrgIdHash != bytes32(0), "AUTH:no voter org");
        memberProposalVotedOrg[proposalId][voterOrgIdHash] = true;
        p.agreeVotes = 1;
        p.voteAcc = keccak256(abi.encodePacked(bytes32(0), voterOrgIdHash, msg.sender, true));
        emit MemberProposalVoted(proposalId, msg.sender, voterOrgIdHash, true, p.agreeVotes, 0, p.tauSnap);
    }

    function _validateProposalTarget(MemberProposal storage p) internal view {
        require(roleOf[p.target] == p.targetRole, "AUTH:target role changed");
        require(orgIdHashOf[p.target] == p.targetOrgIdHash, "AUTH:target org changed");
        if (p.action == MemberAction.ADD_REGULATOR) {
            require(p.targetRole == ROLE_NONE, "AUTH:target exists");
            require(orgOwnerOf[p.orgIdHash] == address(0), "AUTH:org exists");
            return;
        }
        require(p.targetRole == ROLE_REGULATOR, "AUTH:target not regulator");
        RegulatorMembership storage membership = regulatorMembershipOf[p.target];
        require(membership.joinedEpoch == p.targetMembershipEpoch && membership.leftEpoch == 0, "AUTH:target membership changed");
    }

    function _regulatorSnapshot() internal view returns (uint64 epoch, uint32 nSnap, uint32 tauSnap) {
        epoch = currentMembershipEpoch;
        nSnap = regulatorCount;
        tauSnap = tauFor(nSnap);
    }

    function _addMember(address member, uint8 role, bytes32 orgIdHash) internal {
        require(member != address(0), "AUTH:zero member");
        require(_validRole(role), "AUTH:bad role");
        require(roleOf[member] == ROLE_NONE, "AUTH:exists");
        require(!securityDisabled[member], "AUTH:disabled");
        require(orgIdHash != bytes32(0), "AUTH:zero org");
        require(orgOwnerOf[orgIdHash] == address(0), "AUTH:org exists");
        if (role == ROLE_REGULATOR) {
            require(regulatorCount < MAX_REGULATORS, "AUTH:too many regulators");
            currentMembershipEpoch += 1;
            regulatorCount += 1;
            RegulatorMembership memory membership = RegulatorMembership(currentMembershipEpoch, 0, orgIdHash);
            regulatorMembershipOf[member] = membership;
            regulatorMembershipHistory[member].push(membership);
        }
        roleOf[member] = role;
        orgIdHashOf[member] = orgIdHash;
        lastOrgIdHashOf[member] = orgIdHash;
        orgOwnerOf[orgIdHash] = member;
        emit OrgBound(member, orgIdHash);
        emit MemberAdded(member, role, orgIdHash, currentMembershipEpoch);
    }

    function _revokeMember(address member, bytes32 evidenceHash) internal {
        uint8 previousRole = roleOf[member];
        require(previousRole != ROLE_NONE, "AUTH:unknown");
        bytes32 orgIdHash = orgIdHashOf[member];
        if (previousRole == ROLE_REGULATOR) {
            currentMembershipEpoch += 1;
            regulatorCount -= 1;
            _closeRegulatorMembership(member, currentMembershipEpoch);
        }
        roleOf[member] = ROLE_NONE;
        orgIdHashOf[member] = bytes32(0);
        if (orgIdHash != bytes32(0) && orgOwnerOf[orgIdHash] == member) {
            orgOwnerOf[orgIdHash] = address(0);
        }
        emit MemberRevoked(member, previousRole, orgIdHash, evidenceHash, currentMembershipEpoch);
    }

    function _replaceMemberAddress(address oldMember, address newMember) internal {
        require(newMember != address(0), "AUTH:zero member");
        require(roleOf[newMember] == ROLE_NONE, "AUTH:new exists");
        require(!securityDisabled[newMember], "AUTH:new disabled");
        uint8 role = roleOf[oldMember];
        require(role != ROLE_NONE, "AUTH:unknown");
        bytes32 orgIdHash = orgIdHashOf[oldMember];
        require(orgIdHash != bytes32(0), "AUTH:no org");

        if (role == ROLE_REGULATOR) {
            currentMembershipEpoch += 1;
            _closeRegulatorMembership(oldMember, currentMembershipEpoch);
            RegulatorMembership memory membership = RegulatorMembership(currentMembershipEpoch, 0, orgIdHash);
            regulatorMembershipOf[newMember] = membership;
            regulatorMembershipHistory[newMember].push(membership);
        }
        roleOf[oldMember] = ROLE_NONE;
        orgIdHashOf[oldMember] = bytes32(0);
        roleOf[newMember] = role;
        orgIdHashOf[newMember] = orgIdHash;
        lastOrgIdHashOf[newMember] = orgIdHash;
        orgOwnerOf[orgIdHash] = newMember;
        emit MemberAddressChanged(oldMember, newMember, role, orgIdHash, currentMembershipEpoch);
        emit OrgBound(newMember, orgIdHash);
    }

    function _securityDisableMember(address member, bytes32 evidenceHash) internal {
        require(member != address(0), "AUTH:zero member");
        require(evidenceHash != bytes32(0), "AUTH:zero evidence");
        require(!securityDisabled[member], "AUTH:already disabled");

        uint8 previousRole = roleOf[member];
        bytes32 orgIdHash = orgIdHashOf[member];
        if (orgIdHash == bytes32(0)) {
            orgIdHash = lastOrgIdHashOf[member];
        }
        securityDisabled[member] = true;
        if (previousRole == ROLE_REGULATOR) {
            currentMembershipEpoch += 1;
            regulatorCount -= 1;
            _closeRegulatorMembership(member, currentMembershipEpoch);
            emit RegulatorSecurityDisabled(member, orgIdHash, evidenceHash, currentMembershipEpoch);
        }
        roleOf[member] = ROLE_NONE;
        orgIdHashOf[member] = bytes32(0);
        if (orgIdHash != bytes32(0) && orgOwnerOf[orgIdHash] == member) {
            orgOwnerOf[orgIdHash] = address(0);
        }
        emit MemberSecurityDisabled(member, previousRole, orgIdHash, evidenceHash, currentMembershipEpoch);
    }

    function _closeRegulatorMembership(address member, uint64 leftEpoch) internal {
        RegulatorMembership storage current = regulatorMembershipOf[member];
        require(current.joinedEpoch != 0 && current.leftEpoch == 0, "AUTH:no active membership");
        current.leftEpoch = leftEpoch;
        RegulatorMembership[] storage history = regulatorMembershipHistory[member];
        require(history.length > 0, "AUTH:no membership history");
        history[history.length - 1].leftEpoch = leftEpoch;
    }

    function _validRole(uint8 role) private pure returns (bool) {
        return role == ROLE_ADMIN || role == ROLE_EXPERT || role == ROLE_REGULATOR || role == ROLE_ENTERPRISE;
    }
}
