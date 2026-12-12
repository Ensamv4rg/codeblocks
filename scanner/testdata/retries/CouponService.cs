using Microsoft.AspNetCore.Mvc;
using Microsoft.EntityFrameworkCore;

public class ShopDb : DbContext
{
    public DbSet<Coupon> Coupons { get; set; }
    public DbSet<Order> Orders { get; set; }
}

public class Coupon { public string Id { get; set; } public string Code { get; set; } }
public class Order { public string Id { get; set; } public string SessionId { get; set; } public decimal Amount { get; set; } public List<Line> Lines { get; set; } }
public class Line { public string Kind { get; set; } public decimal Amount { get; set; } }

[ApiController]
[Route("coupons")]
public class CouponController : ControllerBase
{
    private readonly CouponService _coupons;
    public CouponController(CouponService coupons) { _coupons = coupons; }

    [HttpPost("batch")]
    public async Task<IActionResult> Batch(int count) => Ok(await _coupons.Batch(count));

    [HttpGet("totals")]
    public async Task<IActionResult> Totals(List<string> ids) => Ok(await _coupons.Totals(ids));
}

public class CouponService
{
    private readonly ShopDb _db;
    public CouponService(ShopDb db) { _db = db; }

    // Retry until unique: one existence check per attempt, about one attempt.
    public async Task<string> NewCode(string prefix)
    {
        var code = prefix + Guid.NewGuid().ToString("N").Substring(0, 8);
        if (await CodeExists(code))
        {
            return await NewCode(prefix);
        }
        return code;
    }

    public Task<bool> CodeExists(string code) => _db.Coupons.AnyAsync(c => c.Code == code);

    // A set rejects duplicates within the batch: the do-while runs about once per code.
    private async Task<string> UniqueInBatch(string prefix, HashSet<string> taken)
    {
        string code;
        do
        {
            code = await NewCode(prefix);
        } while (!taken.Add(code));
        return code;
    }

    // The for loop is real: one new code per coupon.
    public async Task<List<string>> Batch(int count)
    {
        var taken = new HashSet<string>();
        var codes = new List<string>();
        for (int i = 0; i < count; i++)
        {
            codes.Add(await UniqueInBatch("C", taken));
        }
        return codes;
    }

    // Retries are capped by a fixed limit.
    public async Task<bool> SaveWithRetry(Coupon c)
    {
        var attempts = 0;
        while (attempts < MaxRetries)
        {
            attempts++;
            _db.Coupons.Add(c);
            if (await _db.SaveChangesAsync() > 0) return true;
        }
        return false;
    }
    private const int MaxRetries = 3;

    // One GROUP BY query: the lambdas are translated to SQL, not looped over.
    public Task<List<decimal>> Totals(List<string> ids) =>
        _db.Orders
            .Where(o => ids.Contains(o.SessionId))
            .SelectMany(o => o.Lines.Where(l => l.Kind == "credit").Select(l => new { o.SessionId, l.Amount }))
            .GroupBy(x => x.SessionId)
            .Select(g => g.Sum(x => x.Amount))
            .ToListAsync();

    // A query kept in a variable and finished later is still one query.
    public async Task<int> Sold(string sessionId)
    {
        var q = _db.Orders.AsNoTracking().Where(o => o.SessionId == sessionId);
        return await q.CountAsync();
    }

    // Real N+1: a query per id, inside a loop.
    public async Task<List<Order>> OneByOne(List<string> ids)
    {
        var result = new List<Order>();
        foreach (var id in ids)
        {
            result.Add(await _db.Orders.FirstOrDefaultAsync(o => o.Id == id));
        }
        return result;
    }

    // In-memory LINQ is a real loop.
    public decimal Sum(List<Order> orders) => orders.Where(o => o.Amount > 0).Sum(o => o.Amount);
}
