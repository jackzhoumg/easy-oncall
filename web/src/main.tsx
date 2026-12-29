import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter } from "react-router";
import { App } from "./app";
import "./index.css";

// 浏览器入口：把 React 树挂到 index.html 里的 #root。
// StrictMode 在开发环境会故意多跑一遍 effect，用来暴露“忘记清理订阅”这类问题。
// BrowserRouter 用 History API 管理前端路由，刷新页面时仍由服务端把 index.html 交回来。
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <BrowserRouter>
      <App />
    </BrowserRouter>
  </StrictMode>,
);
