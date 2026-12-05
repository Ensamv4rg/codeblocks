using MailKit.Net.Smtp;

namespace Client.Services;

public class Helpers
{
    private readonly IHubContext<StatusHub> _hub;
    private readonly IObservable<int> _status;

    public string Create(int id) => Create(id, "default");

    public string Create(int id, string label) => label + id;

    public async Task Notify()
    {
        await _hub.Clients.All.SendAsync("StatusUpdated", 1);
        _status.Subscribe(x => Console.WriteLine("status changed"));
    }

    public async Task Mail(MimeMessage message)
    {
        using var client = new SmtpClient();
        await client.SendAsync(message);
    }

    public int Retry(Func<bool> more)
    {
        var n = 0;
        for (var round = 0; round < 50 && more(); round++)
        {
            n++;
        }
        return n;
    }
}
