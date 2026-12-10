import { useEffect, useState } from 'react';
import { Button, Text } from 'react-native';

export function HomeScreen() {
  const [items, setItems] = useState([]);
  const load = async () => setItems(await (await fetch('https://api.example-shop.com/items')).json());
  useEffect(() => { load(); }, []);
  return <Button onPress={load} title="Reload" />;
}

export function Badge() {
  return <Text>new</Text>;
}
