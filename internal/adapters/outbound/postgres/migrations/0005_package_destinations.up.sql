-- ADR 0021: the delivery station of a package, copied from LabelIssued's
-- optional destinationStationNodeId. A node id only, never an address. Filled
-- forward: a package with no row has an unknown destination.
CREATE TABLE package_destinations (
    tracking_number TEXT PRIMARY KEY,
    station_node_id TEXT NOT NULL
);
