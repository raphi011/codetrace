using Shop;

var cents = args.Select(int.Parse).ToArray();
var sum = 0;
foreach (var c in cents) sum += c;
Console.WriteLine(Till.Say(sum));
return sum > 100 ? 1 : 0;

partial class Program;

public static class Till
{
    public static string Say(int sum) => $"{sum} cents";
}
