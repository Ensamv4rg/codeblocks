var builder = WebApplication.CreateBuilder(args);
builder.Services.Configure<PaySettings>(builder.Configuration.GetSection("Pay"));
builder.Services.AddScoped<PayService>();
builder.Services.AddScoped<IPayments, PayService>();
var app = builder.Build();
app.MapControllers();
app.Run();
