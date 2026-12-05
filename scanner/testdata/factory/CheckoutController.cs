using CloudinaryDotNet;
using Microsoft.AspNetCore.Mvc;

[ApiController]
[Route("api/checkout")]
public class CheckoutController : ControllerBase
{
    private readonly PaymentsFactory _factory;
    private readonly Cloudinary _cloudinary;

    public CheckoutController(PaymentsFactory factory, Cloudinary cloudinary)
    {
        _factory = factory;
        _cloudinary = cloudinary;
    }

    [HttpPost]
    public async Task<IActionResult> Pay(decimal amount, CancellationToken token)
    {
        var receipt = await _factory.Charge(Provider.Pay, amount, token);
        var upload = await _cloudinary.UploadAsync(new RawUploadParams());
        return Ok(receipt);
    }
}

[ApiController]
[Route("api/refunds")]
public class RefundController : ControllerBase
{
    private readonly IPayments _payments;

    public RefundController(IPayments payments) => _payments = payments;

    [HttpPost]
    public async Task<IActionResult> Refund(decimal amount, CancellationToken token) =>
        Ok(await _payments.Charge(-amount, token));
}
