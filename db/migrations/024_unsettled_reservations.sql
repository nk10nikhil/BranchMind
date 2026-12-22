-- Preview only outstanding units. Historical rows remain in the ledger.
CREATE INDEX unsettled_reservations ON usage_reservations(org_id, run_id)
 INCLUDE(units) WHERE settled_at IS NULL;
