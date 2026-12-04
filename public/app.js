(() => {
  'use strict';

  const joinScreen = document.getElementById('join-screen');
  const joinForm = document.getElementById('join-form');
  const usernameInput = document.getElementById('username-input');
  const roomInput = document.getElementById('room-input');

  const chatApp = document.getElementById('chat-app');
  const connStatus = document.getElementById('conn-status');
  const roomListEl = document.getElementById('room-list');
  const meUsernameEl = document.getElementById('me-username');
  const leaveBtn = document.getElementById('leave-btn');

  const chatTitleEl = document.getElementById('chat-title');
  const disconnectBanner = document.getElementById('disconnect-banner');
  const reconnectBtn = document.getElementById('reconnect-btn');
  const messagesEl = document.getElementById('messages');
  const messageForm = document.getElementById('message-form');
  const messageInput = document.getElementById('message-input');
  const sendBtn = document.getElementById('send-btn');

  let ws = null;
  let username = '';
  let currentRoom = 'general';

  // Open a WebSocket connection to /ws/{room}?username={username}
  function connect(room) {
    if (ws) {
      ws.onclose = null;
      ws.close();
    }

    currentRoom = room;
    chatTitleEl.textContent = `#${room}`;
    messagesEl.innerHTML = '';
    updateActiveRoom();

    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const url = `${protocol}//${window.location.host}/ws/${encodeURIComponent(room)}?username=${encodeURIComponent(username)}`;

    ws = new WebSocket(url);

    ws.onopen = () => {
      connStatus.textContent = 'Online';
      connStatus.className = 'badge online';
      disconnectBanner.classList.add('hidden');
      messageInput.disabled = false;
      sendBtn.disabled = false;
      messageInput.focus();
    };

    ws.onmessage = (event) => {
      const msg = JSON.parse(event.data);
      appendMessage(msg);
    };

    ws.onclose = () => {
      connStatus.textContent = 'Offline';
      connStatus.className = 'badge offline';
      messageInput.disabled = true;
      sendBtn.disabled = true;
      disconnectBanner.classList.remove('hidden');
    };
  }

  function updateActiveRoom() {
    for (const item of roomListEl.querySelectorAll('.nav-item')) {
      item.classList.toggle('active', item.dataset.room === currentRoom);
    }
  }

  function appendMessage(msg) {
    // System join/leave messages
    if (msg.msg_type === 'join' || msg.msg_type === 'leave') {
      const div = document.createElement('div');
      div.className = 'system-msg';
      div.textContent = `[${msg.timestamp}] ${msg.content}`;
      messagesEl.appendChild(div);
      messagesEl.scrollTop = messagesEl.scrollHeight;
      return;
    }

    // Regular chat message
    const wrapper = document.createElement('div');
    wrapper.className = msg.sender === username ? 'message own' : 'message';

    const meta = document.createElement('div');
    meta.className = 'message-meta';

    const author = document.createElement('strong');
    author.textContent = msg.sender;

    const time = document.createElement('span');
    time.textContent = msg.timestamp;

    meta.appendChild(author);
    meta.appendChild(time);

    const text = document.createElement('div');
    text.className = 'message-text';
    text.textContent = msg.content;

    wrapper.appendChild(meta);
    wrapper.appendChild(text);
    messagesEl.appendChild(wrapper);
    messagesEl.scrollTop = messagesEl.scrollHeight;
  }

  // Join button
  joinForm.addEventListener('submit', (e) => {
    e.preventDefault();
    username = usernameInput.value.trim() || 'Anonymous';
    const room = roomInput.value.trim() || 'general';

    meUsernameEl.textContent = username;
    joinScreen.classList.add('hidden');
    chatApp.classList.remove('hidden');

    connect(room);
  });

  // Send message as JSON: { "content": "..." }
  messageForm.addEventListener('submit', (e) => {
    e.preventDefault();
    const content = messageInput.value.trim();
    if (!content || !ws || ws.readyState !== WebSocket.OPEN) return;

    ws.send(JSON.stringify({ content }));
    messageInput.value = '';
  });

  // Switch rooms from the sidebar
  roomListEl.addEventListener('click', (e) => {
    const item = e.target.closest('.nav-item');
    if (!item || !item.dataset.room) return;
    if (item.dataset.room !== currentRoom) {
      connect(item.dataset.room);
    }
  });

  // Leave chat
  leaveBtn.addEventListener('click', () => {
    if (ws) {
      ws.onclose = null;
      ws.close();
      ws = null;
    }
    chatApp.classList.add('hidden');
    joinScreen.classList.remove('hidden');
    disconnectBanner.classList.add('hidden');
  });

  // Reconnect button
  reconnectBtn.addEventListener('click', () => connect(currentRoom));
})();
