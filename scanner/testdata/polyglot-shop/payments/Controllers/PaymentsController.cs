using Microsoft.AspNetCore.Mvc;
using Payments.Fraud;
using Payments.Gateway;
using Payments.Ledger;

namespace Payments.Controllers;

[ApiController]
[Route("payments")]
public class PaymentsController : ControllerBase
{
    private readonly FraudScorer _fraud;
    private readonly StripeClient _stripe;
    private readonly LedgerRecorder _ledger;

    public PaymentsController(FraudScorer fraud, StripeClient stripe, LedgerRecorder ledger)
    {
        _fraud = fraud;
        _stripe = stripe;
        _ledger = ledger;
    }

    [HttpPost("charge")]
    public async Task<IActionResult> Charge(ChargeRequest req)
    {
        if (_fraud.Score(req) > 0.9) return Forbid();
        var chargeId = await _stripe.CreateChargeAsync(req.UserId, req.Amount);
        await _ledger.Record(chargeId, req.Amount);
        return Ok(chargeId);
    }
}
