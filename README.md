# go-kit

Shared Go building blocks for HTTP services: clock, tenant scope, JWT auth, RFC 9457 problem responses, Postgres pool and migrations, test kits (Postgres, Keycloak realm, token signer, log recorder), lifecycle runner and house lint analyzers.

Status: step 1 of the reference-service build. Layer, wrapper and mapping import rules are depguard rules in .golangci.yml; the one house analyzer left is lint/notags.

`make test` runs the unit tests (`-short` skips container tests); `make lint` needs the kit `.golangci.yml`.

## Numbers, cents and frozen rows

`numberseries` gives out numbers without gaps, from 1 in each year, for each tenant and series. Take the number in the transaction that stores the record: the series is held until that ends, and a rollback gives the number back. Keep slow work out of that transaction, and take from several series always in the same order.

```go
numbers := numberseries.Numbers{Clock: clock.System{}, Zone: zone}
err := pool.InTx(ctx, func(tx pg.Tx) error {
	number, err := numbers.Take(ctx, tx, scope, "tickets")
	if err != nil {
		return err
	}
	return storeTicket(ctx, tx, number)
})
```

`numberseries.Check` compares how many records you have of one year, and the highest, with the numbers given out. Give your table a unique index on tenant, series, year and number: without it, records 1, 1 and 3 look complete.

`SetLast` is for an operator and keeps who, why, old and new. The number never goes below one that `Take` gave out in that year. A mistyped number can be set again; the new call replaces the number and `NoRecords`. You need it in three cases:

- The clock was wrong: one number taken in the wrong year blocks the series until that date. Fix the clock, then set the last number of the right year.
- A backup was restored: the series went back with it, and `Check` cannot see that. Nobody may take a number until `SetLast` is done, or a number that people outside hold is given out twice; the package cannot know this, so your app must block it. Set the last number that people outside hold, then enter the lost records.
- You go on with an older series: set its last number, and in `NoRecords` how many numbers of that year have no record in your table.

`money` calculates with whole cents. `Percent` rounds once and shares the cents out: 5% of three times 10.10 is 1.52, shared as 0.51, 0.51 and 0.50. `Part` splits an amount over partial quantities so that all parts add up to it.

`frozen` keeps rows as they were written. Call it in the migration that creates the table; the second argument names a boolean column whose rows may be deleted, for example sample data. Only a plain table can be frozen, without partitions, parents or children. The check runs only once: later nobody may give the table a child or attach it as a partition, because rows there are not frozen:

```sql
SELECT platform.freeze('shop.receipts', 'sample');
SELECT platform.freeze('shop.receipt_files');
```

Store `frozen.SealOf(content)` beside a file and call `Check` before you hand the file out. Three can get past the trigger: the owner of the table, a superuser, and a role that may set `session_replication_role`. The app must connect as none of them.

## A demo login that stays in the demo

`demolimit` holds back one role: it passes only in the tenants you name and on the routes you list, everything else is 403 `demo_account`. No tenants means it is refused everywhere. People with other roles are not limited; a token without any role is refused. A missing role, a role with space around it, or a route that does not parse or names no method, fails in `New`.

Write each route exactly as you register it and mount the limit on the innermost route, directly around its handler. The limit sees only the pattern matched by the last router before it. Two things it cannot see, and the demo login passes in both:

- A router behind it. If the outer route `GET /v1/items/{id}` is listed and leads to another router, every route of that router is open, also an unlisted `GET /v1/items/export`.
- A prefix removed by `http.StripPrefix`. If `GET /v1/items` is listed, the same pattern under a stripped `/admin` is open too. Never reuse a listed pattern under a stripped prefix.

If no router ran before it, or the last one matched an unlisted pattern such as `/v1/`, the demo login is refused.

```go
limit, err := demolimit.New(demolimit.Config{Role: "shop-demo", Tenants: demoTenants, Routes: []string{"GET /v1/items"}})
mux.Handle("GET /v1/items", auth.Middleware(verifier)(limit.Middleware(items)))
```
