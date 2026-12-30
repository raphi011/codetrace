using System;
using System.Collections.Generic;
using System.Linq;

namespace Shop
{
    public class Item
    {
        public string Sku { get; }
        public int Cents { get; }
        public Item(string sku, int cents) { Sku = sku; Cents = cents; }
        public override string ToString() => throw new InvalidOperationException("nobody asked");
    }

    public class Cart
    {
        private readonly List<Item> items = new List<Item>();
        private readonly string token;

        public Cart(string token) => this.token = token;

        public int Count => items.Count;

        public Cart Add(Item item)
        {
            if (item == null) throw new ArgumentNullException(nameof(item));
            items.Add(item);
            return this;
        }

        public int Total()
        {
            var sum = 0;
            foreach (var item in items)
            {
                sum += item.Cents;
            }
            return sum > 1000 ? Discount(sum) : sum;
        }

        private static int Discount(int sum) => sum - sum / 20;

        public IEnumerable<string> Skus() => items.Select(i => i.Sku);
    }
}
