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

`numberseries.Check` compares your records of one year with the numbers given out. It cannot see numbers lost with a restored backup, because the series goes back with it.

`money` calculates with whole cents. `Percent` rounds once and shares the cents out: 5% of three times 10.10 is 1.52, shared as 0.51, 0.51 and 0.50. `Part` splits an amount over partial quantities so that all parts add up to it.

`frozen` keeps rows as they were written. Call it in the migration that creates the table; the second argument names a boolean column whose rows may be deleted, for example sample data:

```sql
SELECT platform.freeze('shop.receipts', 'sample');
SELECT platform.freeze('shop.receipt_files');
```

Store `frozen.SealOf(content)` beside a file and call `Check` before you hand the file out. The owner of the table can switch the trigger off, so the app must connect as another role.
