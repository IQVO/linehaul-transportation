# ADR 0021: sort plans, containers and misroutes

## Status

Accepted (2026-12-25). Decisions 2 and 6 are built with this ADR; decision 3 and the `SortPlanPublished` part of decision 7 (migration
`0006_sort_plans`) followed; the container part of decisions 4 and 7 (open, scan, close with manifest,
`ContainerClosed`, migration `0007_containers`) came next, then loading a container (`ContainerLoaded`, migration
`0008_load_containers`), and last decision 5 (`PackageMisrouted`, migration `0009_misroutes`).

## Context

The network has SORTATION_CENTER nodes and loads that pass through them, but nothing says which departure serves which
delivery station, packages cannot be grouped, and a package sorted the wrong way is not detected. `LabelIssued` may name the
delivery station as `destinationStationNodeId` (shipping-and-tracking ADR 0019); until now this context ignored it.

## Decision

1. Sort-centre operations live in this context: loads at sort nodes are already its own.
2. The delivery station is copied from `LabelIssued` into the read model `package_destinations` (port
   `ports.PackageDestinations`, migration `0005_package_destinations`), keyed by tracking number. It is written when the field
   is present and is a valid node id, and deleted on `LabelVoided`. An absent or invalid value stores nothing and the label is
   processed as before: the destination is **unknown**, and an unknown destination is accepted and never checked. There is no
   backfill.
3. A sort plan per sort node and local date maps each station to one departure and a sort position. It is replaced whole.
4. A container (BAG, CAGE, PALLET) has one destination station, is closed with a manifest and loaded whole onto a load, all
   packages or none. It is internal: `LoadDeparted` and `LoadArrived` keep the flat package list.
5. A misroute is refused with 409 `package-misrouted` and recorded: the first OUTCOME problem type, which amends ADR 0015
   decision 6. Direct package scans on loads and scans into containers are both checked, only where a plan exists.
6. Without a sort plan every behaviour is as before.
7. New events `SortPlanPublished`, `ContainerClosed`, `ContainerLoaded` (analytics) and `PackageMisrouted`; the catalogue of
   ADR 0004 gains each one in the change that publishes it.

Containers (first part of decision 4):

- Opening needs an entry for the station in the node's sort plan of **today**, in the node's time zone.
- A package is in at most one OPEN or CLOSED container (partial unique index), and a package on an OPEN or CLOSED load is
  not put into a container (`package-already-loaded`).
- Scanning checks the destination of the package (below).

Loading a container (the rest of decision 4):

- `POST /loads/{loadId}/containers` needs a CLOSED container and an OPEN load of a SCHEDULED departure
  (`illegal-transition` otherwise). A container already on that load changes nothing.
- The container must be at the load's origin and its station must be the departure's destination, or the origin's sort plan
  of the departure's local date must map the station to that departure. Otherwise, a container at another node included,
  the answer is `container-destination-mismatch`.
- All packages or none: `load-over-capacity`, `departure-full` (booked at once on LINEHAUL and AIR, one
  `DepartureCapacityChanged`) and `package-already-loaded` (a package of the manifest is on an active load, this one
  included; only a race between a scan into a container and a scan onto a load leads there) add nothing.
- The container becomes LOADED and no longer holds its packages: at the next sort centre they are scanned again.
- A direct scan onto a load of a package in an OPEN or CLOSED container is `package-already-contained`.

Misroutes (decision 5):

- A scan into a container is a misroute when the package's station is known and is not the container's.
- A direct scan onto a load is a misroute when the origin node's sort plan of the departure's local date maps the package's
  station to another departure and the load does not end at that station. No plan, no entry, no node view or no usable time
  zone means no check; no new error is introduced on those paths.
- The checks run after the existing ones of the scan (state, repeat, `package-already-contained`, `package-already-loaded`,
  `load-over-capacity`) and before the booking. A repeated scan of a package already there is not checked again.
- Loading a whole container is not checked per package: its station is checked against the route
  (`container-destination-mismatch`).
- The use case commits the `Misroute` row and `PackageMisrouted` in the unit of work, then returns the refusal. Under an
  `Idempotency-Key` the 409 is stored, so a repeat records nothing; a new key is a new scan and a new misroute.
- Counters: `linehaul.misroutes` and `linehaul.packages.loaded` (attribute `via` = `container` or `direct`), and
  `linehaul.packages.unknown_destination` (accepted scans that a check would have covered had the station been known).

## Consequences

- Destinations are known only for labels consumed after this is deployed, and only where shipping-and-tracking knows the
  station (never on a return label).
- Sort plans will have to be republished when a departure is cancelled.
- A container is re-sorted package by package at the next sort centre; cross-docking a whole container and containers with
  several stations are not in the first version.
- The service will not verify that a package is physically at the node.
- No personal data: node ids and tracking numbers only.
