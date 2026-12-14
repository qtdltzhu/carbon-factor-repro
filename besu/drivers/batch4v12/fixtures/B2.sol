// SPDX-License-Identifier: MIT
pragma solidity ^0.8.19;

// Transaction-path reference: same ABI decoder and return width as CarbonMatcherV2.
// No factor lookup, storage, business event, idempotency, or emission calculation.
contract B2 {
    function matchAndCalculate(bytes32, uint32, uint16, bytes32, uint64, uint256)
        external pure returns (uint256) { return 0; }
}
