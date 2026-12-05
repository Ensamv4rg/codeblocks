namespace Payments.Ledger;

public class LedgerRecorder
{
    private readonly PaymentsDbContext _db;

    public LedgerRecorder(PaymentsDbContext db) { _db = db; }

    public async Task Record(string chargeId, decimal amount)
    {
        _db.Entries.Add(new LedgerEntry(chargeId, amount));
        await _db.SaveChangesAsync();
    }
}
