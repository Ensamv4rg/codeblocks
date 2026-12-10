import 'package:flutter/material.dart';
import 'screens/orders.dart';

void main() {
  runApp(const ShopApp());
}

class ShopApp extends StatelessWidget {
  const ShopApp({super.key});

  @override
  Widget build(BuildContext context) => MaterialApp(home: OrdersScreen());
}
