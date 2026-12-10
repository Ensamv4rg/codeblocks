import 'package:flutter/material.dart';
import '../api.dart';

class OrdersScreen extends StatefulWidget {
  @override
  State<OrdersScreen> createState() => _OrdersState();
}

class _OrdersState extends State<OrdersScreen> {
  final api = ShopApi();

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    await api.orders();
  }

  void _order() {
    api.placeOrder();
  }

  @override
  Widget build(BuildContext context) {
    return Column(children: [
      ElevatedButton(onPressed: _order, child: const Text('Order')),
      TextButton(onPressed: () => setState(() {}), child: const Text('Refresh')),
    ]);
  }
}
