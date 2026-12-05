const { Kafka } = require('kafkajs');
const { sendOrderEmail } = require('./email');

const kafka = new Kafka({ brokers: ['kafka:9092'] });
const consumer = kafka.consumer({ groupId: 'notifications' });

async function start() {
  await consumer.subscribe({ topic: 'order-events' });
  await consumer.run({
    eachMessage: async ({ message }) => {
      await sendOrderEmail(JSON.parse(message.value.toString()));
    },
  });
}

start();
