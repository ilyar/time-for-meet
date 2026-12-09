import './style.css';
import { route } from './ui/views';

void route();
window.addEventListener('hashchange', () => void route());
