using Microsoft.Extensions.Options;

public enum Provider { Pay, Other }

public interface IPayments
{
    Task<string> Charge(decimal amount, CancellationToken token);
}

public class PayRequest
{
    public HttpMethod method { get; set; }
    public string url { get; set; }
}

public class PayService : IPayments
{
    private readonly PaySettings _settings;
    private readonly HttpClient _httpClient;

    public PayService(IOptionsMonitor<PaySettings> options, IHttpClientFactory factory)
    {
        _settings = options.CurrentValue;
        _httpClient = factory.CreateClient();
        _httpClient.BaseAddress = new Uri(_settings.BaseUrl);
    }

    public async Task<string> Charge(decimal amount, CancellationToken token)
    {
        var request = new PayRequest { method = HttpMethod.Post, url = "/api/v1/charges" };
        return await Send(request, token);
    }

    private async Task<string> Send(PayRequest payload, CancellationToken token)
    {
        var message = new HttpRequestMessage(payload.method, payload.url);
        var response = await _httpClient.SendAsync(message, token);
        return await response.Content.ReadAsStringAsync(token);
    }
}

public class FakePayService : IPayments
{
    public Task<string> Charge(decimal amount, CancellationToken token) => Task.FromResult("fake-receipt");
}

// Primary constructor: its parameters are fields.
public class ChargeJobs(IPayments payments)
{
    public Task<string> Run(decimal amount) => payments.Charge(amount, CancellationToken.None);
}

public class Notifier
{
    private readonly IServiceProvider _sp;

    public Notifier(IServiceProvider sp) => _sp = sp;

    private IPayments Provider() => _sp.GetRequiredService<IPayments>();

    public async Task<string> Notify(decimal amount)
    {
        // A local typed by what the call returns.
        var payments = Provider();
        return await payments.Charge(amount, CancellationToken.None);
    }

    public async Task<string> Pay(object client, decimal amount) =>
        // Unknown receiver: matched by name, but never to a controller action.
        await ((dynamic)client).Refund(amount, CancellationToken.None);
}

public class PaymentsFactory
{
    private readonly IServiceProvider _services;

    public PaymentsFactory(IServiceProvider services) => _services = services;

    private IPayments Resolve(Provider provider) => provider switch
    {
        Provider.Pay => _services.GetRequiredService<PayService>(),
        _ => throw new NotSupportedException()
    };

    public Task<string> Charge(Provider provider, decimal amount, CancellationToken token) =>
        Resolve(provider).Charge(amount, token);
}
