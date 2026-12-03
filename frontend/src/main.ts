import { createApp } from 'vue';
import App from './App.vue';
import { createApi, readApiMode } from './api';
import './style.css';

const apiMode = readApiMode(import.meta.env.VITE_API_MODE, import.meta.env.PROD);

createApp(App, { api: createApi(apiMode), apiMode }).mount('#app');
