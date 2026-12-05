using Polly;

namespace Payments.Gateway;

public class StripeClient
{
    private readonly HttpClient _http = new() { Timeout = TimeSpan.FromSeconds(3) };
    private readonly IAsyncPolicy _retry = Policy.Handle<HttpRequestException>().RetryAsync(2);
    private readonly IAsyncPolicy _breaker = Policy.Handle<HttpRequestException>().CircuitBreakerAsync(5, TimeSpan.FromSeconds(30));

    public async Task<string> CreateChargeAsync(string userId, decimal amount)
    {
        var response = await _retry.ExecuteAsync(() =>
            _http.PostAsync("https://api.stripe.com/v1/charges", Form(userId, amount)));
        return await response.Content.ReadAsStringAsync();
    }
}
