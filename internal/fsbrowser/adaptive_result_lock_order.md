# Adaptive result lock order

Acquire locks from top to bottom. A caller may skip levels, but must never
acquire an earlier level while holding a later one.

| Order | Owner | Rule |
| --- | --- | --- |
| 1 | Browser/manager lifecycle and disk admission | Register or resolve owners, then release before waiting for store work, producers, or cleanup. |
| 2 | Stable facade lifecycle lease | Acquire a lease before the mutation gate or backing pointer. Close marks the facade closing, then waits with its condition mutex released. |
| 3 | Stable facade mutation/promotion gate | Serializes append, sort publication, promotion, range selection, and close. Never invoke providers or wait for readers while holding a browser lifecycle lock. |
| 4 | Backing publication/use lock | Resolve and use the current backing while read-locked. Promotion swaps the pointer while write-locked; the facade lease prevents close from retiring it underneath the caller. |
| 5 | Generic backing data/sort locks | Canonical data precedes published-order mutation. Range selection holds the facade mutation/order gate so it cannot mix orders. |
| 6 | Selection lock and transient workspace ownership | Snapshot selection exceptions before scanning. Release selection locks before callbacks, disk transactions, cleanup, or admission waits. |
| 7 | Archive session sort, view order, and view/selection ownership | Browser archive ownership precedes session sort, which precedes a view order. Do not wait for an index lease while holding a view/selection lock. |
| 8 | Close/shutdown waits | Mark closing and detach new work first; wait groups, promotion completion, retired backing leases, and filesystem cleanup happen with all earlier locks released. |

Backing pointers are never used outside the publication/use lock. Close waits
for facade leases before taking the mutation gate; a reader must therefore be
able to finish without acquiring a lifecycle lock held by the waiter.
