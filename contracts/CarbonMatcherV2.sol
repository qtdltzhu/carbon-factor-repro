// SPDX-License-Identifier: MIT
pragma solidity ^0.8.19;

import "./AuthorityGovernorV2.sol";
import "./FactorRegistryV2.sol";

/**
 * CarbonMatcherV2
 *
 * V2 matching requires real enterprise signatures for committed
 * calculations and keeps estimate as a read-only view path.
 */
contract CarbonMatcherV2 {
    AuthorityGovernorV2 public immutable gov;
    FactorRegistryV2 public immutable reg;

    struct CalculationRecord {
        bool exists;
        bytes32 orgIdHash;
        address enterpriseAddress;
        bytes32 cid;
        uint32 factorVersion;
        bytes32 requestHash;
        uint256 activityData;
        uint256 emissionX1e4;
        uint64 calculatedAt;
    }

    mapping(bytes32 => bool) public processedCalculations;
    mapping(bytes32 => CalculationRecord) private calculationRecords;

    event EmissionCalculatedV2(
        bytes32 indexed calculationId,
        address indexed enterprise,
        bytes32 indexed cid,
        bytes32 enterpriseOrgIdHash,
        uint32 matchedVersion,
        bytes32 requestHash,
        uint256 activityData,
        uint256 emissionX1e4,
        uint64 calculatedAt
    );

    constructor(AuthorityGovernorV2 _gov, FactorRegistryV2 _reg) {
        require(address(_gov) != address(0), "MATCH:zero gov");
        require(address(_reg) != address(0), "MATCH:zero registry");
        require(address(_reg.gov()) == address(_gov), "MATCH:governor mismatch");
        gov = _gov;
        reg = _reg;
    }

    function estimateEmission(
        uint32 regionCode,
        uint16 industryCode,
        bytes32 factorType,
        uint64 activityTs,
        uint256 activityData
    )
        external
        view
        returns (bytes32 cid, uint32 matchedVersion, uint128 factorValue, uint256 emissionX1e4)
    {
        require(activityTs <= uint64(block.timestamp), "MATCH:future activity");
        cid = reg.cidOf(regionCode, industryCode, factorType);
        (matchedVersion, factorValue) = reg.findMatch(cid, activityTs, msg.sender);
        require(matchedVersion != 0, "MATCH:no live factor covers (t,s)");
        emissionX1e4 = activityData * uint256(factorValue);
    }

    function calculationKey(bytes32 enterpriseOrgIdHash, bytes32 calculationId) public pure returns (bytes32) {
        return keccak256(abi.encode(enterpriseOrgIdHash, calculationId));
    }

    function requestHashOf(
        uint32 regionCode,
        uint16 industryCode,
        bytes32 factorType,
        uint64 activityTs,
        uint256 activityData
    ) public pure returns (bytes32) {
        return keccak256(abi.encode(regionCode, industryCode, factorType, activityTs, activityData));
    }

    function getCalculationRecord(address enterprise, bytes32 calculationId)
        external
        view
        returns (CalculationRecord memory record)
    {
        bytes32 enterpriseOrgIdHash = gov.votingOrgIdHashOf(enterprise);
        require(enterpriseOrgIdHash != bytes32(0), "MATCH:no enterprise org");
        return calculationRecords[calculationKey(enterpriseOrgIdHash, calculationId)];
    }

    function getCalculationRecordByOrg(bytes32 enterpriseOrgIdHash, bytes32 calculationId)
        external
        view
        returns (CalculationRecord memory record)
    {
        require(enterpriseOrgIdHash != bytes32(0), "MATCH:zero org");
        return calculationRecords[calculationKey(enterpriseOrgIdHash, calculationId)];
    }

    function matchAndCalculate(
        bytes32 calculationId,
        uint32 regionCode,
        uint16 industryCode,
        bytes32 factorType,
        uint64 activityTs,
        uint256 activityData
    ) external returns (uint256 emissionX1e4) {
        require(gov.roleOf(msg.sender) == gov.ROLE_ENTERPRISE(), "MATCH:not enterprise");
        require(calculationId != bytes32(0), "MATCH:zero calculation");
        require(activityTs <= uint64(block.timestamp), "MATCH:future activity");

        bytes32 enterpriseOrgIdHash = gov.orgIdHashOf(msg.sender);
        require(enterpriseOrgIdHash != bytes32(0), "MATCH:no enterprise org");
        bytes32 idempotencyKey = calculationKey(enterpriseOrgIdHash, calculationId);
        require(!processedCalculations[idempotencyKey], "MATCH:duplicate calculation");

        bytes32 cid = reg.cidOf(regionCode, industryCode, factorType);
        (uint32 matchedVersion, uint128 factorValue) = reg.findMatch(cid, activityTs, msg.sender);
        require(matchedVersion != 0, "MATCH:no live factor covers (t,s)");

        emissionX1e4 = activityData * uint256(factorValue);
        bytes32 requestHash = requestHashOf(regionCode, industryCode, factorType, activityTs, activityData);
        uint64 calculatedAt = uint64(block.timestamp);
        processedCalculations[idempotencyKey] = true;
        calculationRecords[idempotencyKey] = CalculationRecord({
            exists: true,
            orgIdHash: enterpriseOrgIdHash,
            enterpriseAddress: msg.sender,
            cid: cid,
            factorVersion: matchedVersion,
            requestHash: requestHash,
            activityData: activityData,
            emissionX1e4: emissionX1e4,
            calculatedAt: calculatedAt
        });
        emit EmissionCalculatedV2(
            calculationId,
            msg.sender,
            cid,
            enterpriseOrgIdHash,
            matchedVersion,
            requestHash,
            activityData,
            emissionX1e4,
            calculatedAt
        );
    }
}
