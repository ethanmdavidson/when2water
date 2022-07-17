import http from 'k6/http';
import { sleep } from 'k6';

export default function () {
  sleep(1.5-Math.random());
  http.get('http://localhost:3000/');
}
