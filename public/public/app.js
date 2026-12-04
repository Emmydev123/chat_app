(() => {
  'use strict';

  // Grab references to HTML elements
  const joinScreen = document.getElementById('join-screen');
  const joinForm = document.getElementById('join-form');
  const joinStatus = document.getElementById('join-status');
  const joinError = document.getElementById('join-error');
  const joinBtn = document.getElementById('join-btn');
  const usernameInput = document.getElementById('username-input');

  const chatApp = document.getElementById('chat-app');
  const connStatus = document.getElementById('conn-status');
  const roomListEl = document.getElementById('room-list');
  const userListEl = document.getElementById('user-list');
  const onlineCountEl = document.getElementById('online-count');
  const meUsernameEl = document.getElementById('me-username');
  const leaveBtn = document.getElementById('leave-btn');

  const chatTitleEl = document.getElementById('chat-title');
  const chatSubtitleEl = document.getElementById('chat-subtitle');
  const disconnectBanner = document.getElementById('disconnect-banner');
  const reconnectBtn = document.getElementById('reconnect-btn');
  const messagesEl = document.getElementById('messages');
  const messageForm = document.getElementById('message-form');
  const messageInput = document.getElementById('message-input');
  const sendBtn = document.getElementById('send-btn');

  // Client-side state
  let ws = null;
  let myUsername = null;
  let rooms = ['general', 'random'];
  let onlineUsers = [];

  // Active chat can be a group room ({ kind: 'room', name: 'general' })
  // or a 1-to-1 direct message ({ kind: 'dm', name: 'Bob' })
  let activeChat = { kind: 'room', name: 'general' };

  const roomMessages = new Map(); // roomName -> list of messages
  const dmMessages = new Map();   // username -> list of private messages
  const unreadCounts = new Map(); // "room:general" or "dm:Bob" -> count

  function formatTime(iso) {
    const date = iso ? new Date(iso) : new Date();
    return date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  }

  function sendJSON(obj) {
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify(obj));
    }
  }

  /**
   * Open a WebSocket connection to the Node.js server.
   */
  function connect() {
    if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) {
      return;
    }

    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsUrl = `${protocol}//${window.location.host}/ws`;

    joinStatus.textContent = 'Connecting...';
    joinBtn.disabled = true;

    ws = new WebSocket(wsUrl);

    ws.addEventListener('open', () => {
      joinStatus.textContent = 'Connected';
      joinBtn.disabled = false;
      connStatus.textContent = 'Online';
      connStatus.className = 'badge online';
      disconnectBanner.classList.add('hidden');
      messageInput.disabled = false;
      sendBtn.disabled = false;

      // Re-join automatically if the user was already logged in before reconnecting
      if (myUsername) {
        sendJSON({ type: 'join', username: myUsername });
      }
    });

    ws.addEventListener('message', (event) => {
      const msg = JSON.parse(event.data);
      handleServerMessage(msg);
    });

    ws.addEventListener('close', () => {
      joinStatus.textContent = 'Disconnected';
      joinBtn.disabled = true;
      connStatus.textContent = 'Offline';
      connStatus.className = 'badge offline';
      messageInput.disabled = true;
      sendBtn.disabled = true;

      if (myUsername) {
        disconnectBanner.classList.remove('hidden');
      }
    });
  }

  /**
   * Handle each JSON message type sent by the server.
   */
  function handleServerMessage(msg) {
    if (msg.type === 'welcome') {
      myUsername = msg.username;
      rooms = msg.rooms || rooms;
      onlineUsers = msg.users || [];
      activeChat = { kind: 'room', name: msg.currentRoom || 'general' };
      roomMessages.set(activeChat.name, msg.history || []);

      meUsernameEl.textContent = myUsername;
      joinError.classList.add('hidden');
      joinScreen.classList.add('hidden');
      chatApp.classList.remove('hidden');

      renderSidebar();
      renderMessages();
      messageInput.focus();
      return;
    }

    if (msg.type === 'room_history') {
      roomMessages.set(msg.room, msg.history || []);
      if (activeChat.kind === 'room' && activeChat.name === msg.room) {
        renderMessages();
      }
      return;
    }

    if (msg.type === 'group_message') {
      const list = roomMessages.get(msg.room) || [];
      list.push(msg);
      roomMessages.set(msg.room, list);

      if (activeChat.kind === 'room' && activeChat.name === msg.room) {
        appendMessage(msg);
      } else {
        addUnread(`room:${msg.room}`);
        renderSidebar();
      }
      return;
    }

    if (msg.type === 'direct_message') {
      // Determine who the other person in the 1-to-1 conversation is
      const peer = msg.from === myUsername ? msg.to : msg.from;
      const list = dmMessages.get(peer) || [];
      list.push(msg);
      dmMessages.set(peer, list);

      if (activeChat.kind === 'dm' && activeChat.name === peer) {
        appendMessage(msg);
      } else {
        addUnread(`dm:${peer}`);
        renderSidebar();
      }
      return;
    }

    if (msg.type === 'user_joined' || msg.type === 'user_left') {
      onlineUsers = msg.users || onlineUsers;
      const notice = {
        type: 'system',
        text: msg.type === 'user_joined'
          ? `${msg.username} joined the chat`
          : `${msg.username} left the chat`,
        timestamp: msg.timestamp,
      };
      const general = roomMessages.get('general') || [];
      general.push(notice);
      roomMessages.set('general', general);

      renderSidebar();
      if (activeChat.kind === 'room' && activeChat.name === 'general') {
        appendMessage(notice);
      }
      return;
    }

    if (msg.type === 'error') {
      if (!myUsername) {
        joinError.textContent = msg.message;
        joinError.classList.remove('hidden');
      } else {
        appendMessage({ type: 'system', text: `Error: ${msg.message}` });
      }
    }
  }

  function addUnread(key) {
    unreadCounts.set(key, (unreadCounts.get(key) || 0) + 1);
  }

  function openChat(kind, name) {
    activeChat = { kind, name };
    unreadCounts.delete(`${kind}:${name}`);

    if (kind === 'room') {
      sendJSON({ type: 'join_room', room: name });
    }

    renderSidebar();
    renderMessages();
    messageInput.focus();
  }

  function renderSidebar() {
    // Render public group rooms
    roomListEl.innerHTML = '';
    for (const room of rooms) {
      const li = document.createElement('li');
      const isActive = activeChat.kind === 'room' && activeChat.name === room;
      li.className = isActive ? 'nav-item active' : 'nav-item';
      li.textContent = `# ${room}`;

      const unread = unreadCounts.get(`room:${room}`) || 0;
      if (unread > 0) {
        const badge = document.createElement('span');
        badge.className = 'unread';
        badge.textContent = String(unread);
        li.appendChild(badge);
      }

      li.addEventListener('click', () => openChat('room', room));
      roomListEl.appendChild(li);
    }

    // Render online users (click any other user for 1-to-1 DM)
    userListEl.innerHTML = '';
    onlineCountEl.textContent = String(onlineUsers.length);

    for (const user of onlineUsers) {
      const li = document.createElement('li');
      const isMe = user === myUsername;
      const isActive = activeChat.kind === 'dm' && activeChat.name === user;
      li.className = isActive ? 'nav-item active' : 'nav-item';
      li.textContent = isMe ? `${user} (you)` : user;

      const unread = unreadCounts.get(`dm:${user}`) || 0;
      if (unread > 0) {
        const badge = document.createElement('span');
        badge.className = 'unread';
        badge.textContent = String(unread);
        li.appendChild(badge);
      }

      if (!isMe) {
        li.addEventListener('click', () => openChat('dm', user));
      }

      userListEl.appendChild(li);
    }
  }

  function renderMessages() {
    if (activeChat.kind === 'room') {
      chatTitleEl.textContent = `#${activeChat.name}`;
      chatSubtitleEl.textContent = 'Group chat';
      messageInput.placeholder = `Message #${activeChat.name}...`;
    } else {
      chatTitleEl.textContent = `@${activeChat.name}`;
      chatSubtitleEl.textContent = 'Direct message';
      messageInput.placeholder = `Message @${activeChat.name}...`;
    }

    messagesEl.innerHTML = '';
    const map = activeChat.kind === 'room' ? roomMessages : dmMessages;
    const list = map.get(activeChat.name) || [];

    for (const msg of list) {
      appendMessage(msg);
    }
  }

  function appendMessage(msg) {
    if (msg.type === 'system') {
      const div = document.createElement('div');
      div.className = 'system-msg';
      div.textContent = msg.text;
      messagesEl.appendChild(div);
      messagesEl.scrollTop = messagesEl.scrollHeight;
      return;
    }

    const wrapper = document.createElement('div');
    wrapper.className = msg.from === myUsername ? 'message own' : 'message';

    const meta = document.createElement('div');
    meta.className = 'message-meta';

    const author = document.createElement('strong');
    author.textContent = msg.from;

    const time = document.createElement('span');
    time.textContent = formatTime(msg.timestamp);

    meta.appendChild(author);
    meta.appendChild(time);

    const text = document.createElement('div');
    text.className = 'message-text';
    text.textContent = msg.text;

    wrapper.appendChild(meta);
    wrapper.appendChild(text);
    messagesEl.appendChild(wrapper);
    messagesEl.scrollTop = messagesEl.scrollHeight;
  }

  // Form & button events
  joinForm.addEventListener('submit', (e) => {
    e.preventDefault();
    joinError.classList.add('hidden');
    const name = usernameInput.value.trim();
    if (!name) return;
    sendJSON({ type: 'join', username: name });
  });

  messageForm.addEventListener('submit', (e) => {
    e.preventDefault();
    const text = messageInput.value.trim();
    if (!text) return;

    if (activeChat.kind === 'room') {
      sendJSON({ type: 'group_message', room: activeChat.name, text });
    } else {
      sendJSON({ type: 'direct_message', to: activeChat.name, text });
    }

    messageInput.value = '';
  });

  leaveBtn.addEventListener('click', () => {
    sendJSON({ type: 'leave' });
    myUsername = null;
    chatApp.classList.add('hidden');
    joinScreen.classList.remove('hidden');
    usernameInput.value = '';
    setTimeout(() => connect(), 250);
  });

  reconnectBtn.addEventListener('click', () => connect());

  // Start connecting as soon as the page loads
  connect();
})();
