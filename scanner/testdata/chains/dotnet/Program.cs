var builder = WebApplication.CreateBuilder(args);
builder.Services.AddHttpClient<GeoClient>(c => c.BaseAddress = new Uri(builder.Configuration["Geo:BaseUrl"]!));
var app = builder.Build();
app.Run();
