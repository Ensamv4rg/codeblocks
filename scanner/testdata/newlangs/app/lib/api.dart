import 'package:dio/dio.dart';

class ShopApi {
  final Dio _dio = Dio(BaseOptions(baseUrl: const String.fromEnvironment('API_URL')));

  Future<List<dynamic>> orders() async {
    final res = await _dio.get('/orders');
    return res.data;
  }

  Future<void> placeOrder() async {
    await _dio.post('/orders', data: {});
  }

  double total(List<double> prices) {
    var sum = 0.0;
    for (final p in prices) {
      sum += p;
    }
    return sum;
  }
}
