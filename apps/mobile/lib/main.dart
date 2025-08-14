import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:web_socket_channel/io.dart';

void main() {
  runApp(const BeChatApp());
}

class BeChatApp extends StatelessWidget {
  const BeChatApp({super.key});
  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'BeChat',
      theme: ThemeData(colorScheme: ColorScheme.fromSeed(seedColor: Colors.green), useMaterial3: true),
      home: const BeChatHome(),
    );
  }
}

class BeChatHome extends StatefulWidget {
  const BeChatHome({super.key});
  @override
  State<BeChatHome> createState() => _BeChatHomeState();
}

class _BeChatHomeState extends State<BeChatHome> {
  int _tab = 0;
  String? _userId;
  String? _displayName;

  @override
  void initState() {
    super.initState();
    _loadProfile();
  }

  Future<void> _loadProfile() async {
    final prefs = await SharedPreferences.getInstance();
    var uid = prefs.getString('userId');
    if (uid == null || uid.isEmpty) {
      uid = 'u${DateTime.now().millisecondsSinceEpoch % 100000}';
      await prefs.setString('userId', uid);
    }
    setState(() {
      _userId = uid;
      _displayName = prefs.getString('displayName') ?? 'BeChat user';
    });
  }

  @override
  Widget build(BuildContext context) {
    final screens = [
      ChatsScreen(currentUserId: _userId),
      const CallsScreen(),
      const StatusScreen(),
      SettingsScreen(currentUserId: _userId, displayName: _displayName, onChanged: (name) async {
        final prefs = await SharedPreferences.getInstance();
        await prefs.setString('displayName', name);
        setState(() { _displayName = name; });
      }),
    ];
    return Scaffold(
      appBar: AppBar(title: const Text('BeChat')),
      body: _userId == null ? const Center(child: CircularProgressIndicator()) : screens[_tab],
      bottomNavigationBar: NavigationBar(
        selectedIndex: _tab,
        onDestinationSelected: (i) => setState(() => _tab = i),
        destinations: const [
          NavigationDestination(icon: Icon(Icons.chat_bubble_outline), selectedIcon: Icon(Icons.chat_bubble), label: 'Chats'),
          NavigationDestination(icon: Icon(Icons.call_outlined), selectedIcon: Icon(Icons.call), label: 'Calls'),
          NavigationDestination(icon: Icon(Icons.camera_outlined), selectedIcon: Icon(Icons.camera_alt), label: 'Status'),
          NavigationDestination(icon: Icon(Icons.settings_outlined), selectedIcon: Icon(Icons.settings), label: 'Settings'),
        ],
      ),
    );
  }
}

class ChatsScreen extends StatefulWidget {
  final String? currentUserId;
  const ChatsScreen({super.key, required this.currentUserId});
  @override
  State<ChatsScreen> createState() => _ChatsScreenState();
}

class _ChatsScreenState extends State<ChatsScreen> {
  final List<_Conversation> _conversations = [];
  final TextEditingController _peerController = TextEditingController();
  final TextEditingController _server = TextEditingController(text: 'ws://127.0.0.1:8090/ws');

  void _newChat() {
    final me = widget.currentUserId;
    final peer = _peerController.text.trim();
    if (me == null || peer.isEmpty) return;
    final room = _dmRoom(me, peer);
    setState(() {
      _conversations.insert(0, _Conversation(title: peer, room: room));
      _peerController.clear();
    });
    Navigator.of(context).push(MaterialPageRoute(builder: (_) => ChatDetailScreen(
      title: peer,
      room: room,
      me: me,
      serverUrl: _server.text.trim(),
    )));
  }

  @override
  Widget build(BuildContext context) {
    return Column(children: [
      Padding(
        padding: const EdgeInsets.all(12),
        child: Row(children: [
          Expanded(child: TextField(controller: _peerController, decoration: const InputDecoration(labelText: 'Start chat with userId'))),
          const SizedBox(width: 8),
          FilledButton(onPressed: _newChat, child: const Text('Start')),
        ]),
      ),
      Padding(
        padding: const EdgeInsets.symmetric(horizontal: 12),
        child: TextField(controller: _server, decoration: const InputDecoration(labelText: 'Server (dev) WS URL')),
      ),
      const SizedBox(height: 8),
      Expanded(
        child: ListView.separated(
          itemCount: _conversations.length,
          separatorBuilder: (_, __) => const Divider(height: 1),
          itemBuilder: (context, index) {
            final c = _conversations[index];
            return ListTile(
              leading: const CircleAvatar(child: Icon(Icons.person)),
              title: Text(c.title),
              subtitle: Text(c.room),
              onTap: () {
                if (widget.currentUserId == null) return;
                Navigator.of(context).push(MaterialPageRoute(builder: (_) => ChatDetailScreen(
                  title: c.title,
                  room: c.room,
                  me: widget.currentUserId!,
                  serverUrl: _server.text.trim(),
                )));
              },
            );
          },
        ),
      ),
    ]);
  }
}

String _dmRoom(String a, String b) {
  final pair = [a, b]..sort();
  return 'dm:${pair[0]}_${pair[1]}';
}

class _Conversation {
  final String title;
  final String room;
  _Conversation({required this.title, required this.room});
}

class ChatDetailScreen extends StatefulWidget {
  final String title;
  final String room;
  final String me;
  final String serverUrl;
  const ChatDetailScreen({super.key, required this.title, required this.room, required this.me, required this.serverUrl});
  @override
  State<ChatDetailScreen> createState() => _ChatDetailScreenState();
}

class _ChatDetailScreenState extends State<ChatDetailScreen> {
  final TextEditingController _text = TextEditingController();
  late final IOWebSocketChannel _channel;
  final List<_Msg> _messages = [];
  bool _joined = false;

  @override
  void initState() {
    super.initState();
    _channel = IOWebSocketChannel.connect(widget.serverUrl, pingInterval: const Duration(seconds: 30));
    _channel.sink.add(jsonEncode({'type':'join','room': widget.room,'userId': widget.me}));
    _channel.stream.listen((event) {
      try {
        final m = jsonDecode(event.toString()) as Map<String, dynamic>;
        if (m['type'] == 'joined') { setState(() => _joined = true); return; }
        if (m['type'] == 'message') {
          final msg = _Msg(userId: m['userId'] ?? '', text: m['text'] ?? '', ts: (m['ts'] ?? 0) as int);
          setState(() { _messages.add(msg); });
        }
      } catch (_) {
        // ignore non-JSON
      }
    });
  }

  @override
  void dispose() {
    _channel.sink.close();
    super.dispose();
  }

  void _send() {
    final text = _text.text.trim();
    if (text.isEmpty || !_joined) return;
    final msg = {'type':'message','room': widget.room,'userId': widget.me,'text': text};
    _channel.sink.add(jsonEncode(msg));
    setState(() {
      _messages.add(_Msg(userId: widget.me, text: text, ts: DateTime.now().millisecondsSinceEpoch));
      _text.clear();
    });
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: Text(widget.title)),
      body: Column(children: [
        Expanded(
          child: ListView.builder(
            padding: const EdgeInsets.all(12),
            itemCount: _messages.length,
            itemBuilder: (context, index) {
              final m = _messages[index];
              final isMe = m.userId == widget.me;
              return Align(
                alignment: isMe ? Alignment.centerRight : Alignment.centerLeft,
                child: Container(
                  margin: const EdgeInsets.symmetric(vertical: 4),
                  padding: const EdgeInsets.all(10),
                  decoration: BoxDecoration(
                    color: isMe ? Colors.green.shade100 : Colors.grey.shade200,
                    borderRadius: BorderRadius.circular(12),
                  ),
                  child: Text(m.text),
                ),
              );
            },
          ),
        ),
        SafeArea(
          child: Padding(
            padding: const EdgeInsets.all(8),
            child: Row(children: [
              Expanded(child: TextField(controller: _text, decoration: const InputDecoration(hintText: 'Message'))),
              const SizedBox(width: 8),
              IconButton(onPressed: _send, icon: const Icon(Icons.send)),
            ]),
          ),
        ),
      ]),
    );
  }
}

class _Msg {
  final String userId;
  final String text;
  final int ts;
  _Msg({required this.userId, required this.text, required this.ts});
}

class CallsScreen extends StatelessWidget {
  const CallsScreen({super.key});
  @override
  Widget build(BuildContext context) {
    return const Center(child: Text('Calls (coming soon)'));
  }
}

class StatusScreen extends StatelessWidget {
  const StatusScreen({super.key});
  @override
  Widget build(BuildContext context) {
    return const Center(child: Text('Status (coming soon)'));
  }
}

class SettingsScreen extends StatefulWidget {
  final String? currentUserId;
  final String? displayName;
  final ValueChanged<String> onChanged;
  const SettingsScreen({super.key, required this.currentUserId, required this.displayName, required this.onChanged});
  @override
  State<SettingsScreen> createState() => _SettingsScreenState();
}

class _SettingsScreenState extends State<SettingsScreen> {
  late final TextEditingController _name = TextEditingController(text: widget.displayName ?? 'BeChat user');
  @override
  Widget build(BuildContext context) {
    return ListView(
      padding: const EdgeInsets.all(16),
      children: [
        ListTile(title: const Text('User ID'), subtitle: Text(widget.currentUserId ?? '...')),
        const SizedBox(height: 8),
        TextField(controller: _name, decoration: const InputDecoration(labelText: 'Display name')),
        const SizedBox(height: 8),
        FilledButton(onPressed: () => widget.onChanged(_name.text.trim()), child: const Text('Save')),
      ],
    );
  }
}
