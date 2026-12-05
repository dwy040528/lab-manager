import { createApp } from 'vue'
import axios from 'axios'
import ElementPlus from 'element-plus'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import { createRouter, createWebHashHistory } from 'vue-router'
import 'element-plus/dist/index.css'
import './style.css'
import App from './App.vue'

const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: '/login', component: App, meta: { public: true } },
    { path: '/register', component: App, meta: { public: true } },
    { path: '/forbidden', component: App },
    { path: '/:module?', component: App },
  ],
})

router.beforeEach(async to => {
  if (to.meta.public) return true
  try {
    const { data } = await axios.get('/api/auth/session')
    const module = typeof to.params.module === 'string' ? to.params.module : 'dashboard'
    if (to.path !== '/forbidden' && !data.mustChangePassword && !data.capabilities?.[module]?.read) return '/forbidden'
    return true
  } catch (error: any) {
    if (error.response?.status === 401) return { path: '/login', query: { redirect: to.fullPath } }
    return false
  }
})
createApp(App).use(router).use(ElementPlus, { locale: zhCn }).mount('#app')
