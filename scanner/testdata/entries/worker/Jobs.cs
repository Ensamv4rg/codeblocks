using Hangfire;
using Microsoft.AspNetCore.SignalR;

public class Startup
{
    public void Configure()
    {
        RecurringJob.AddOrUpdate<CleanupJob>("cleanup", j => j.Run(), Cron.Hourly());
    }
}

public class CleanupJob
{
    private readonly AppDbContext _db;
    public async Task Run() => await _db.SaveChangesAsync();
}

public class Poller : BackgroundService
{
    private readonly AppDbContext _db;
    protected override async Task ExecuteAsync(CancellationToken token)
    {
        while (!token.IsCancellationRequested)
        {
            await _db.SaveChangesAsync(token);
        }
    }
}

public class ChatHub : Hub
{
    private readonly AppDbContext _db;
    public async Task Send(string message) => await _db.SaveChangesAsync(Room(message));

    // A helper clients can't call.
    public static string Room(string id) => $"room:{id}";
}
