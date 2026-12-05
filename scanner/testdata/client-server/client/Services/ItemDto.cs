namespace Client.Services;

public class ItemDto
{
    public int Id { get; set; }
    public string Name { get; set; } = "";
    public decimal Price { get; set; }
}

public class Catalog
{
    public string Label(ItemDto item) => item.Name + " " + item.Price;

    public ItemDto Make() => new ItemDto { Id = 1, Name = "x" };
}
