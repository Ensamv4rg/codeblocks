const sgMail = require('@sendgrid/mail');

function renderTemplate(order) {
  let html = '<ul>';
  for (const line of order.lines) {
    html += `<li>${line.name}</li>`;
  }
  return html + '</ul>';
}

async function sendOrderEmail(order) {
  const html = renderTemplate(order);
  await sgMail.send({ to: order.email, subject: 'Your order', html });
}

module.exports = { sendOrderEmail };
